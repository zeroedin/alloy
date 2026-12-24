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
	"github.com/zeroedin/alloy/internal/config"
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
func pageFile(cfg *config.Config, page *content.Page) string {
	if page.SourcePath != "" {
		return page.SourcePath
	}
	if page.RelPath == "" {
		return ""
	}
	// The pages pagination makes have no SourcePath, only their file's
	// RelPath. A plugin's page has a RelPath that names no file.
	path := filepath.Join(resolveDir(cfg.ProjectRoot, cfg.Structure.Content), filepath.FromSlash(page.RelPath))
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return ""
	}
	return path
}

// pageError adds page to err, a render failure that no template file
// explains, such as a layout that doesn't exist.
func pageError(cfg *config.Config, page *content.Page, err error) error {
	return &builderr.Error{Stage: builderr.StageRender, Page: pageFile(cfg, page), Err: err}
}

// frontMatterTemplateError adds page to err, from a template in page's front
// matter. Its line isn't known: Liquid counts from the start of the value.
func frontMatterTemplateError(cfg *config.Config, page *content.Page, err error) error {
	file := pageFile(cfg, page)
	return &builderr.Error{Stage: builderr.StageRender, File: file, Page: file, Err: err}
}

// permalinkError adds page to err, from resolving its permalink. The page's
// file is at fault only when it sets the permalink itself: a _data.yaml can
// set it too.
func permalinkError(cfg *config.Config, page *content.Page, err error) error {
	if s, ok := page.FrontMatter["permalink"].(string); ok && hasTemplateSyntax([]byte(s)) {
		return frontMatterTemplateError(cfg, page, err)
	}
	return pageError(cfg, page, err)
}

// layoutError adds to err the page being rendered, and the layout at path
// that failed, or the partial it uses.
func layoutError(cfg *config.Config, page *content.Page, path string, err error) error {
	e := &builderr.Error{Stage: builderr.StageRender, File: path, Page: pageFile(cfg, page), Err: err}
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
func contentError(cfg *config.Config, page *content.Page, rendered []byte, err error) error {
	file := pageFile(cfg, page)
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
// in the file. Without one clear match it returns 0, and the tag itself when
// there's only one on that line.
func sourceLine(raw []byte, bodyLine int, rendered []byte, line int) (int, string) {
	// Tags in code samples are escaped in the HTML and attribute values can
	// be, so both sides are compared unescaped.
	source := html.UnescapeString(string(raw))
	body := 0
	for i := 1; i < bodyLine; i++ {
		next := strings.IndexByte(source[body:], '\n')
		if next < 0 {
			return 0, ""
		}
		body += next + 1
	}

	found, markup := 0, ""
	for _, span := range liquidMarkup.FindAllIndex(rendered, -1) {
		if 1+bytes.Count(rendered[:span[1]], []byte("\n")) != line {
			continue
		}
		tag := html.UnescapeString(string(rendered[span[0]:span[1]]))
		nth := strings.Count(html.UnescapeString(string(rendered[:span[0]])), tag)
		at := nthIndex(source[body:], tag, nth)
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
		tag = html.UnescapeString(string(rendered[span[0]:span[1]]))
	}
	return tag
}

// nthIndex returns the index of the nth sub in s, counting from 0. When s
// has only one, that's the one: a render hook can repeat text in the HTML.
// It returns -1 when there's no nth.
func nthIndex(s, sub string, nth int) int {
	if strings.Count(s, sub) == 1 {
		return strings.Index(s, sub)
	}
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

// renderHookError adds to err the file in layouts/_markup/ of the render hook
// whose template is source.
func renderHookError(layoutsDir string, hooks map[string]string, source string, err error) error {
	e := &builderr.Error{Stage: builderr.StageRender, Err: err}
	for name, src := range hooks {
		if src == source {
			e.File = filepath.Join(layoutsDir, "_markup", "render-"+name+".liquid")
		}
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
