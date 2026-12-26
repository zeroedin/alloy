package pipeline

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/plugin"
	tmpl "github.com/zeroedin/alloy/internal/template"
)

// This file adds to a pipeline error what the pipeline knows about it: the
// page being built, the template's file and the line in it (issue #1542).
// Each function returns an error with err's message.

// WriteBuildErrors writes .alloy/build-errors.json with the broken links and
// the errors of a build or rebuild, and an empty list when there are none.
// Build and BuildIncremental call it; alloy dev does too when a rebuild fails
// outside them.
func WriteBuildErrors(projectRoot string, broken []builderr.Warning, errs ...error) {
	var reports []builderr.Report
	for _, err := range errs {
		if err != nil {
			reports = append(reports, builderr.Describe(err, projectRoot))
		}
	}
	if err := builderr.Write(projectRoot, reports, broken); err != nil {
		log.Printf("warning: writing .alloy/build-errors.json: %v", err)
	}
}

// pageFile returns the content file page comes from, or "" for a page with
// none: a taxonomy page, or one a plugin added.
func pageFile(page *content.Page) string {
	if page.SourcePath != "" {
		return page.SourcePath
	}
	return page.PaginatedFrom
}

// pageError adds page to err, a render failure that no template file
// explains, such as a layout that doesn't exist.
func pageError(page *content.Page, err error) error {
	return &builderr.Error{Stage: builderr.StageRender, Page: pageFile(page), Err: err}
}

// frontMatterTemplateError adds page to err, from a template in page's front
// matter. Its line isn't known: Liquid counts from the start of the value.
func frontMatterTemplateError(page *content.Page, err error) error {
	file := pageFile(page)
	return &builderr.Error{Stage: builderr.StageRender, File: file, Page: file, Err: err}
}

// permalinkError adds page to err, from resolving its permalink. The page's
// file is at fault only when it sets the permalink itself: a _data.yaml can
// set it too.
func permalinkError(page *content.Page, err error) error {
	if s, ok := page.FrontMatter["permalink"].(string); ok && hasTemplateSyntax([]byte(s)) {
		return frontMatterTemplateError(page, err)
	}
	return pageError(page, err)
}

// layoutError adds to err the page being rendered, and the layout at path
// that failed, or the partial it uses.
func layoutError(page *content.Page, path string, err error) error {
	e := &builderr.Error{Stage: builderr.StageRender, File: path, Page: pageFile(page), Err: err}
	var te *tmpl.Error
	if !errors.As(err, &te) {
		return e
	}
	if te.Partial != "" {
		e.File, e.Line = te.Partial, te.Line
		return e
	}
	if te.Line > 0 {
		if raw, readErr := os.ReadFile(path); readErr == nil {
			// Liquid counts from the end of the layout's front matter.
			stripped := tmpl.StripLayoutFrontMatter(string(raw))
			e.Line = te.Line + strings.Count(string(raw), "\n") - strings.Count(stripped, "\n")
		}
	}
	return e
}

// layoutRenderError is layoutError for a layout that parses but fails to
// render: it adds where the values on the failing line came from too.
func (rc *RenderContext) layoutRenderError(page *content.Page, path string, err error) error {
	err = layoutError(page, path, err)
	raw, readErr := os.ReadFile(path)
	if readErr != nil {
		return err
	}
	return rc.withValues(page, tmpl.StripLayoutFrontMatter(string(raw)), true, err)
}

// markdownFunc renders Markdown to the HTML that's then run as Liquid. It also
// returns the text that went through render hooks.
type markdownFunc func(body []byte) (rendered, hooked []byte, err error)

// contentError adds to err the page whose body failed to render as Liquid.
// rendered is the text Liquid was given: the body after its format's own
// rendering. markdown does that rendering for a Markdown page, and is nil for
// other formats.
func contentError(page *content.Page, rendered []byte, markdown markdownFunc, err error) error {
	file := pageFile(page)
	e := &builderr.Error{Stage: builderr.StageRender, File: file, Page: file, Err: err}
	var te *tmpl.Error
	if !errors.As(err, &te) {
		return e
	}
	if te.Partial != "" {
		e.File, e.Line = te.Partial, te.Line
		return e
	}
	if file == "" || te.Line == 0 {
		return e
	}
	line := te.Line // every format but Markdown keeps the body's lines
	if markdown != nil {
		line, e.Markup = sourceLine(page.Body, rendered, te.Line, markdown)
	}
	if line > 0 {
		e.Line = max(page.BodyLine, 1) + line - 1
	}
	return e
}

var liquidMarkup = regexp.MustCompile(`(?s)\{\{.*?\}\}|\{%.*?%\}`)

// sourceLine returns the line of body, a page's Markdown, that the Liquid tag
// on the given line of rendered, its HTML, comes from. It returns 0 when the
// tag's origin isn't certain or the line has tags from different lines, and
// the tag when there's only one.
func sourceLine(body, rendered []byte, line int, markdown markdownFunc) (int, string) {
	sources := liquidMarkup.FindAllIndex(body, -1)
	origins := tagOrigins(body, sources, rendered, markdown)
	found, markup, tags := 0, "", 0
	for i, span := range liquidMarkup.FindAllIndex(rendered, -1) {
		tag := rendered[span[0]:span[1]]
		first := 1 + bytes.Count(rendered[:span[0]], []byte("\n"))
		breaks := bytes.Count(tag, []byte("\n"))
		if line < first || line > first+breaks {
			continue
		}
		from := 0
		if origins != nil && origins[i] >= 0 {
			source := sources[origins[i]]
			if bytes.Count(body[source[0]:source[1]], []byte("\n")) == breaks {
				from = 1 + bytes.Count(body[:source[0]], []byte("\n")) + line - first
			}
		}
		tags++
		if tags == 1 {
			found, markup = from, html.UnescapeString(string(tag))
		} else {
			markup = ""
			if from != found {
				found = 0
			}
		}
	}
	if found > 0 {
		return found, ""
	}
	return 0, markup
}

// tagNumber matches the number that tagOrigins adds to a tag.
var tagNumber = regexp.MustCompile(`alloytag(\d+)x`)

// tagOrigins returns, for each Liquid tag in rendered, which one of sources,
// the tags in body, it is, or -1 when that isn't certain. Markdown can move,
// repeat or leave out a tag, so its text and its place say little: markdown
// renders body once more with a number in each tag, and the number tells.
//
// A render hook can make something else of its text with the numbers in it,
// such as another of two equal tags, or change a number. So when a tag went
// through one, equal tags aren't certain. It returns nil when the tags with a
// number aren't those in rendered.
func tagOrigins(body []byte, sources [][]int, rendered []byte, markdown markdownFunc) []int {
	if tagNumber.Match(body) {
		return nil // the page has such a text of its own
	}
	var numbered []byte
	at := 0
	for i, source := range sources {
		end := source[1] - len("}}")
		if body[end-1] == '-' && end-1 >= source[0]+len("{{") {
			end--
		}
		numbered = append(numbered, body[at:end]...)
		if body[source[0]+1] == '%' {
			numbered = append(numbered, ' ') // the tag's name can end here
		}
		numbered = fmt.Appendf(numbered, "alloytag%06dx", i)
		at = end
	}
	out, hooked, err := markdown(append(numbered, body[at:]...))
	if err != nil {
		return nil
	}

	// The text of a tag, without the number and what its place does to it.
	text := func(tag []byte) string {
		tag = tagNumber.ReplaceAll(tag, nil)
		return strings.ReplaceAll(html.UnescapeString(string(tag)), " ", "")
	}
	number := func(m [][]byte) int {
		if n, err := strconv.Atoi(string(m[1])); err == nil && n < len(sources) {
			return n
		}
		return -1
	}
	texts := make([]string, len(sources))
	equal := map[string]int{}
	for i, source := range sources {
		texts[i] = text(body[source[0]:source[1]])
		equal[texts[i]]++
	}
	uncertain := map[string]bool{}
	for _, tag := range liquidMarkup.FindAll(hooked, -1) { // a tag in a code sample is escaped
		for _, m := range tagNumber.FindAllSubmatch(tag, -1) {
			if n := number(m); n >= 0 && equal[texts[n]] > 1 {
				uncertain[texts[n]] = true
			}
		}
	}

	want, got := liquidMarkup.FindAll(rendered, -1), liquidMarkup.FindAll(out, -1)
	if len(got) != len(want) {
		return nil
	}
	origins := make([]int, len(got))
	for i, tag := range got {
		if text(tag) != text(want[i]) {
			return nil
		}
		origins[i] = -1
		if m := tagNumber.FindSubmatch(tag); m != nil {
			if n := number(m); n >= 0 && texts[n] == text(tag) && !uncertain[texts[n]] {
				origins[i] = n
			}
		}
	}
	return origins
}

// markdownError adds to err, from rendering Markdown, the file of the render
// hook that failed, if one did.
func markdownError(layoutsDir string, err error) error {
	var he *content.RenderHookError
	if !errors.As(err, &he) {
		return err
	}
	e := &builderr.Error{
		Stage: builderr.StageRender,
		File:  filepath.Join(layoutsDir, "_markup", "render-"+he.Hook+".liquid"),
		Err:   err,
	}
	var te *tmpl.Error
	if errors.As(err, &te) {
		if te.Partial != "" {
			e.File = te.Partial
		}
		e.Line = te.Line
	}
	return e
}

// hookError adds the hook to err, a failure to use what the hook returned
// that the hook runner didn't see.
func hookError(event plugin.HookName, err error) error {
	return &builderr.Error{Stage: builderr.StageHook, Hook: string(event), Err: err}
}

// dataError marks err as a failure to load the data files.
func dataError(err error) error {
	return &builderr.Error{Stage: builderr.StageData, Err: err}
}
