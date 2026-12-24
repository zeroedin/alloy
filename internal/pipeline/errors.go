package pipeline

import (
	"bytes"
	"errors"
	"html"
	"log"
	"os"
	"path/filepath"
	"regexp"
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
// rendering.
func contentError(page *content.Page, rendered []byte, err error) error {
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
	raw, readErr := os.ReadFile(file)
	if readErr != nil {
		return e
	}
	bodyLine := max(page.BodyLine, 1)
	if filepath.Ext(page.RelPath) != ".md" && bytes.HasSuffix(raw, page.Body) {
		// Every format but Markdown keeps the body's lines.
		e.Line = bodyLine + te.Line - 1
		return e
	}
	e.Line, e.Markup = sourceLine(raw, bodyLine, rendered, te.Line)
	return e
}

var liquidMarkup = regexp.MustCompile(`(?s)\{\{.*?\}\}|\{%.*?%\}`)

// sourceLine returns the line in raw, a content file whose body starts at
// bodyLine, of the Liquid tag that ends on the given line of rendered, the
// body as HTML. Markdown moves the lines but writes a tag as it is, so the
// tag is matched by its text: the second {{ x }} in the HTML is the second
// in the file. That holds only when both have as many, since the HTML leaves
// out a raw HTML block when unsafe is off and a render hook can repeat text,
// and when nothing moves: a footnote goes to the end, and a link's title goes
// before its text. Without one clear match it returns 0, and the tag itself
// when there's only one on that line.
func sourceLine(raw []byte, bodyLine int, rendered []byte, line int) (int, string) {
	// Tags in code samples are escaped in the HTML and attribute values can
	// be, so both sides are compared unescaped.
	source := unescapeLines(string(raw))
	text := unescapeLines(string(rendered))
	body := 0
	for i := 1; i < bodyLine; i++ {
		next := strings.IndexByte(source[body:], '\n')
		if next < 0 {
			return 0, ""
		}
		body += next + 1
	}

	// A footnote or a link defined apart from its text: [^1]: or [ref]:.
	defined := strings.Contains(source[body:], "]:")
	outside := unescapeLines(outsideTags(rendered))

	found, markup := 0, ""
	for _, span := range liquidMarkup.FindAllIndex(rendered, -1) {
		if 1+bytes.Count(rendered[:span[1]], []byte("\n")) != line {
			continue
		}
		tag := unescapeLines(string(rendered[span[0]:span[1]]))
		nth := strings.Count(unescapeLines(string(rendered[:span[0]])), tag)
		at := -1
		if n := strings.Count(source[body:], tag); n == 1 {
			at = strings.Index(source[body:], tag)
		} else if n == strings.Count(text, tag) && n == strings.Count(outside, tag) && !defined {
			at = nthIndex(source[body:], tag, nth)
		}
		if at < 0 {
			return 0, onlyTag(rendered, line)
		}
		tagLine := 1 + strings.Count(source[:body+at+len(tag)], "\n")
		if found != 0 && tagLine != found {
			return 0, ""
		}
		found, markup = tagLine, ""
	}
	return found, markup
}

// onlyTag returns the Liquid tag that ends on the given line of rendered, or
// "" when there are several.
func onlyTag(rendered []byte, line int) string {
	tag := ""
	for _, span := range liquidMarkup.FindAllIndex(rendered, -1) {
		if 1+bytes.Count(rendered[:span[1]], []byte("\n")) != line {
			continue
		}
		if tag != "" {
			return ""
		}
		tag = unescapeLines(string(rendered[span[0]:span[1]]))
	}
	return tag
}

// outsideTags returns rendered without its HTML tags, and so without the
// attributes that Markdown moves a link's or an image's text to. The Liquid
// tags between them stay.
func outsideTags(rendered []byte) string {
	var b strings.Builder
	inTag := false
	at := 0
	copyTo := func(end int) {
		for ; at < end; at++ {
			switch c := rendered[at]; {
			case c == '<':
				inTag = true
			case c == '>':
				inTag = false
			case !inTag:
				b.WriteByte(c)
			}
		}
	}
	for _, span := range liquidMarkup.FindAllIndex(rendered, -1) {
		copyTo(span[0])
		if !inTag {
			b.Write(rendered[span[0]:span[1]])
		}
		at = span[1]
	}
	copyTo(len(rendered))
	return b.String()
}

// unescapeLines unescapes the HTML entities in s and keeps its lines: a line
// break written as an entity, such as &#10;, becomes a space.
func unescapeLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.ReplaceAll(html.UnescapeString(line), "\n", " ")
	}
	return strings.Join(lines, "\n")
}

// nthIndex returns the index of the nth sub in s, counting from 0, or -1 when
// there's no nth.
func nthIndex(s, sub string, nth int) int {
	at := 0
	for {
		next := strings.Index(s[at:], sub)
		if next < 0 {
			return -1
		}
		at += next
		if nth == 0 {
			return at
		}
		nth--
		at += len(sub)
	}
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
