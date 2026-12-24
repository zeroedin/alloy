package template

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Notifuse/liquidgo/v5/liquid"
)

// Error is a failure to parse or render a Liquid template, with where it
// happened (issue #1542). Its message is the one Alloy has always given,
// without the position liquidgo adds to it.
type Error struct {
	Partial string // the partial's file, when the failure is in a partial
	Line    int    // the line in the partial, or in the parsed template; 0 when unknown
	message string
	err     error
}

func (e *Error) Error() string { return e.message }

func (e *Error) Unwrap() error { return e.err }

// newLiquidError wraps err, from parsing or rendering src under the given
// name. prefix starts the message. includesDir is where partials are.
func newLiquidError(prefix, name, src, includesDir string, err error) *Error {
	e := &Error{message: prefix + ": " + err.Error(), err: err}
	le := liquidErrorIn(err)
	if le == nil {
		return e
	}
	if le.LineNumber != nil {
		e.Line = *le.LineNumber
		// liquidgo puts the position in the message when it has one.
		pos := " ("
		if le.TemplateName != "" {
			pos += le.TemplateName + " "
		}
		pos += "line " + strconv.Itoa(e.Line) + ")"
		e.message = prefix + ": " + strings.Replace(err.Error(), pos, "", 1)
	}
	if le.TemplateName != "" && le.TemplateName != name {
		e.Partial, src = readPartial(includesDir, le.TemplateName)
		if e.Partial == "" {
			// Not a file Alloy can name, so the line is of no use.
			e.Line = 0
			return e
		}
	}
	if m := neverClosed.FindStringSubmatch(e.message); m != nil {
		// liquidgo gives the end of the file, where it stopped looking.
		e.Line = unclosedTagLine(src, m[1])
	} else if e.Line > 0 {
		e.Line = lineOutsideLiquidTag(src, e.Line)
	}
	return e
}

// liquidErrorIn returns the liquidgo error in err, which holds the position,
// or nil.
func liquidErrorIn(err error) *liquid.Error {
	var typed liquid.LiquidError
	if errors.As(err, &typed) {
		return typed.GetError()
	}
	var base *liquid.Error
	errors.As(err, &base)
	return base
}

// readPartial returns the file and the source of the partial name, looked up
// as alloyFileSystem does, or empty strings.
func readPartial(includesDir, name string) (path, src string) {
	if includesDir == "" {
		return "", ""
	}
	for _, path := range partialCandidates(includesDir, name) {
		if b, err := os.ReadFile(path); err == nil {
			return path, string(b)
		}
	}
	return "", ""
}

// partialCandidates returns the files a partial name can be, in the order
// they're tried.
func partialCandidates(includesDir, name string) []string {
	return []string{
		filepath.Join(includesDir, name+".liquid"),
		filepath.Join(includesDir, name+".html"),
	}
}

var neverClosed = regexp.MustCompile(`'([A-Za-z_]\w*)' tag was never closed`)

// unclosedTagLine returns the line of the last name tag in src that has no
// end tag, or 0.
func unclosedTagLine(src, name string) int {
	var open []int
	for _, t := range scanTags(src) {
		switch t.name {
		case name:
			open = append(open, t.start)
		case "end" + name:
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
		}
	}
	if len(open) == 0 {
		return 0
	}
	return lineAt(src, open[len(open)-1])
}

func lineAt(src string, offset int) int {
	return 1 + strings.Count(src[:offset], "\n")
}

// lineOutsideLiquidTag corrects the line liquidgo gives for an error inside
// a {% liquid %} tag. It counts the tag's own lines before it counts the
// statements in it, so its line is too high by the tag's line breaks plus
// one. It returns 0 when line could be either that or a tag of its own: no
// line is better than a wrong one.
func lineOutsideLiquidTag(src string, line int) int {
	var lines []string
	for _, t := range scanTags(src) {
		if t.name != "liquid" {
			continue
		}
		start := lineAt(src, t.start)
		breaks := strings.Count(src[t.start:t.end], "\n")
		inside := line - breaks - 1
		if inside <= start || inside > start+breaks {
			continue
		}
		if lines == nil {
			lines = strings.Split(src, "\n")
		}
		if statement := strings.Trim(lines[inside-1], " \t\r-%}"); statement == "" || strings.HasPrefix(statement, "#") {
			continue // nothing there to fail
		}
		// liquidgo gives any other tag the line it ends on.
		if line <= len(lines) && (strings.Contains(lines[line-1], "%}") || strings.Contains(lines[line-1], "}}")) {
			return 0
		}
		return inside
	}
	return line
}
