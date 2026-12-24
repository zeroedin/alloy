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
// name. prefix starts the message. includesDir is where partials are, and
// shortcodes the names of the shortcodes src and its partials can use.
func newLiquidError(prefix, name, src, includesDir string, shortcodes map[string]bool, err error) *Error {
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
		src = closeInlineShortcodes(src, shortcodes)
	}
	tags := countedTags(src, shortcodes)
	if m := neverClosed.FindStringSubmatch(e.message); m != nil {
		// liquidgo gives the end of the file, where it stopped looking.
		e.Line = unclosedTagLine(tags, m[1])
	} else if le.LineNumber != nil {
		e.Line = lineOf(tags, e.Line)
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

// unclosedTagLine returns the line of the name tag that has no end tag, or 0.
func unclosedTagLine(tags []countedTag, name string) int {
	var open []countedTag
	for _, t := range tags {
		if n := len(open); n > 0 {
			last := open[n-1]
			if last.nested || last.liquid > 0 && last.liquid != t.liquid {
				break // its liquid statement or {% liquid %} tag ended first
			}
		}
		switch t.name {
		case name:
			open = append(open, t)
		case "end" + name:
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
		}
	}
	if len(open) == 0 {
		return 0
	}
	return open[len(open)-1].first
}

// lineOf returns the line of the tag that liquidgo counts as being on line
// counted. It returns 0 when that could be tags on different lines: no line
// is better than a wrong one.
func lineOf(tags []countedTag, counted int) int {
	line := 0
	for _, t := range tags {
		if t.counted != counted || t.last == line {
			continue
		}
		if line > 0 {
			return 0
		}
		line = t.last
	}
	return line
}

// countedTag is a tag, a variable, or a statement in a {% liquid %} tag, that
// liquidgo parses.
type countedTag struct {
	name        string // "" for a variable
	first, last int    // the lines it starts and ends on
	counted     int    // the line liquidgo gives it
	liquid      int    // for a statement, which {% liquid %} tag it's in, from 1
	nested      bool   // it's in a liquid statement, which ends with it
}

// liquidTag is liquidgo's pattern of a tag: the space before its name, its
// name, the space after it, and its markup.
var liquidTag = regexp.MustCompile(`(?s)^\{%-?(\s*)(#|\w+)(\s*)(.*?)-?%\}$`)

// countedTags returns what liquidgo parses in src, in order, with the lines
// it counts. Its count goes wrong in three ways:
//   - a tag gets the line it ends on, plus the line breaks around its name;
//   - each line of a {% liquid %} tag's statements is counted again, from the
//     tag's own line. When there's no line break around the word liquid, the
//     tags after it are too high by that much too. When there is, only a tag
//     that follows with no text between them is;
//   - a liquid statement in a {% liquid %} tag leaves its count for the next
//     statement or tag, and one less when it's empty. That can go below 1.
//
// The body of a {% raw %}, {% comment %} or {% doc %}, or of one of
// shortcodes, is text, so nothing in it is returned. Neither is a comment, or
// what comes after a tag that liquidgo is sure to stop at.
func countedTags(src string, shortcodes map[string]bool) []countedTag {
	tz := newTokenList(src)
	var tags []countedTag
	line, count := 1, 1     // the line reached, and liquidgo's count of it
	own, hasOwn := 0, false // the count a {% liquid %} tag left for the next token only
	liquids := 0
	for k := 0; k < len(tz.tokens); k++ {
		token := tz.tokens[k]
		breaks := strings.Count(token, "\n")
		first := line
		line += breaks
		count += breaks
		counted, isOwn := count, hasOwn
		if isOwn {
			counted = own
		}
		hasOwn = false
		if strings.HasPrefix(token, "{{") {
			tags = append(tags, countedTag{first: first, last: line, counted: counted})
			continue
		}
		if !strings.HasPrefix(token, "{%") {
			continue
		}
		m := liquidTag.FindStringSubmatchIndex(token)
		if m == nil {
			tags = append(tags, countedTag{first: first, last: line, counted: counted})
			continue
		}
		if around := strings.Count(token[m[2]:m[3]]+token[m[6]:m[7]], "\n"); around > 0 {
			counted += around
			isOwn = true
		}
		name, markup := token[m[4]:m[5]], token[m[8]:m[9]]
		if name != "liquid" {
			t := countedTag{name: name, first: first, last: line, counted: counted}
			end := k // the last token of its body
			switch {
			case name == "comment":
				if end = tz.commentEnd(k); end == len(tz.tokens) {
					return append(tags, t)
				}
			case rawEnds[name] != "":
				if end = tz.next(rawEnds[name])[k+1]; end == len(tz.tokens) || markup != "" {
					return append(tags, t)
				}
			case shortcodes[name]:
				tags = append(tags, t)
				for end = k + 1; end < len(tz.tokens) && !isEndTag(tz.tokens[end], "end"+name); end++ {
				}
			default:
				tags = append(tags, t)
			}
			for k < end && k+1 < len(tz.tokens) {
				k++
				breaks := strings.Count(tz.tokens[k], "\n")
				line += breaks
				count += breaks
				if name == "doc" && tz.next("doc")[k] == k { // it can't have a doc in it
					if !isOwn {
						counted = count
					}
					return append(tags, countedTag{name: name, first: line - breaks, last: line, counted: counted})
				}
			}
			continue
		}
		liquids++
		at := first + strings.Count(token[:m[8]], "\n")
		var statements []string // none when there's no markup, not an empty one
		if markup != "" {
			statements = strings.Split(markup, "\n")
		}
		nested, isNested := 0, false // the count a liquid statement left for the next statement only
		for i := 0; i < len(statements); i++ {
			counted++
			name, markup, ok := splitStatement(statements[i])
			if !ok {
				continue
			}
			t := countedTag{first: at + i, last: at + i, counted: counted, liquid: liquids}
			if isNested {
				t.counted = nested
			}
			isNested = false
			for ok && name == "liquid" {
				t.nested = true
				name, markup, ok = splitStatement(markup)
			}
			if t.nested {
				isNested, nested = true, t.counted
				if !ok { // the last liquid is empty: it can't fail
					nested--
					continue
				}
			}
			t.name = name
			switch t.name {
			case "#": // a comment: it can't fail
				continue
			case "comment":
				end := len(statements)
				if !t.nested {
					end = commentStatementEnd(statements, i)
				}
				if end == len(statements) {
					return append(tags, t)
				}
				counted += end - i
				i = end
				continue
			case "raw", "doc": // no statement can end it
				return append(tags, t)
			}
			tags = append(tags, t)
		}
		if isNested {
			own, hasOwn = nested, true
			if !isOwn {
				count = counted
			}
		} else if isOwn {
			own, hasOwn = counted, true
		} else {
			count = counted
		}
	}
	return tags
}

// commentStatementEnd returns the index of the endcomment statement that ends
// the comment at index i, or len(statements).
func commentStatementEnd(statements []string, i int) int {
	depth := 0
	for ; i < len(statements); i++ {
		name, _, _ := splitStatement(statements[i])
		switch name {
		case "comment":
			depth++
		case "endcomment":
			if depth--; depth == 0 {
				return i
			}
		case "raw": // no statement can end it
			return len(statements)
		}
	}
	return len(statements)
}

// liquidStatement is liquidgo's pattern of a statement in a {% liquid %} tag:
// its name and its markup.
var liquidStatement = regexp.MustCompile(`^\s*(#|\w+)\s*(.*)$`)

// splitStatement returns the name and the markup of a statement in a
// {% liquid %} tag. ok is false when there's only space, and the name is ""
// when liquidgo can't read it, which is an error.
func splitStatement(statement string) (name, markup string, ok bool) {
	if strings.Trim(statement, " \t\n\f\r") == "" { // what \s matches
		return "", "", false
	}
	if m := liquidStatement.FindStringSubmatch(statement); m != nil {
		return m[1], m[2], true
	}
	return "", "", true
}
