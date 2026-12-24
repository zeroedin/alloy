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

// WriteBuildErrors writes .alloy/build-errors.json with the errors of a
// build or rebuild, and an empty list when there are none. Build and
// BuildIncremental call it; alloy dev does too when a rebuild fails outside
// them.
func WriteBuildErrors(projectRoot string, errs ...error) {
	var reports []builderr.Report
	for _, err := range errs {
		if err != nil {
			reports = append(reports, builderr.Describe(err, projectRoot))
		}
	}
	if err := builderr.Write(projectRoot, reports); err != nil {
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

// contentError adds to err the page whose body failed to render as Liquid.
// rendered is the text Liquid was given: the body after its format's own
// rendering. markdown does that rendering for a Markdown page, and is nil for
// other formats.
func contentError(page *content.Page, rendered []byte, markdown func([]byte) ([]byte, error), err error) error {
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
// on the given line of rendered, its HTML, comes from. Markdown and the render
// hooks can move, repeat or leave out a tag, so its text and its place say
// little: markdown renders body once more with a number in each tag, and the
// number tells. When the line has tags from different lines, or the numbers
// change what's rendered, it returns 0, and the tag when there's only one.
func sourceLine(body, rendered []byte, line int, markdown func([]byte) ([]byte, error)) (int, string) {
	sources := liquidMarkup.FindAllIndex(body, -1)
	numbers := tagNumbers(body, sources, rendered, markdown)
	found, markup, tags := 0, "", 0
	for i, span := range liquidMarkup.FindAllIndex(rendered, -1) {
		tag := rendered[span[0]:span[1]]
		first := 1 + bytes.Count(rendered[:span[0]], []byte("\n"))
		breaks := bytes.Count(tag, []byte("\n"))
		if line < first || line > first+breaks {
			continue
		}
		from := 0
		if numbers != nil && numbers[i] >= 0 {
			source := sources[numbers[i]]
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

// tagNumber matches the number that tagNumbers adds to a tag.
var tagNumber = regexp.MustCompile(`alloytag(\d+)x`)

// tagNumbers returns, for each Liquid tag in rendered, which one of sources,
// the tags in body, it is, or -1 for a tag that isn't from body. It returns
// nil when body gives other tags with a number in each.
func tagNumbers(body []byte, sources [][]int, rendered []byte, markdown func([]byte) ([]byte, error)) []int {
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
	out, err := markdown(append(numbered, body[at:]...))
	if err != nil {
		return nil
	}
	want, got := liquidMarkup.FindAll(rendered, -1), liquidMarkup.FindAll(out, -1)
	if len(got) != len(want) {
		return nil
	}
	noSpace := func(tag []byte) []byte { return bytes.ReplaceAll(tag, []byte(" "), nil) }
	numbers := make([]int, len(got))
	for i, tag := range got {
		if !bytes.Equal(noSpace(tagNumber.ReplaceAll(tag, nil)), noSpace(want[i])) {
			return nil
		}
		numbers[i] = -1
		if m := tagNumber.FindSubmatch(tag); m != nil {
			numbers[i], _ = strconv.Atoi(string(m[1]))
		}
	}
	return numbers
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
