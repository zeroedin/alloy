package pipeline

import (
	"bytes"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/i18n"
	"github.com/zeroedin/alloy/internal/output"
	"github.com/zeroedin/alloy/internal/pagination"
	tmpl "github.com/zeroedin/alloy/internal/template"
)

// renderPages renders all pages through the markdown and template pipeline.
// When engine is non-nil, it is used for template rendering (with custom filters).
// When engine is nil (incremental/SSR-on-demand paths), the standalone
// RenderTemplate is used with strict filters.
// templateContext builds page's template context. Its site.pages is built
// on first read, once for the renders that share rc.SitePages (issue #1360).
func (rc *RenderContext) templateContext(page *content.Page) *tmpl.TemplateContext {
	tc := tmpl.BuildTemplateContext(page, combinedSiteDataForPage(rc.Cfg, rc.SiteData, rc.LangContexts, page), rc.Pages, rc.CollectionsCtx, rc.TaxonomiesCtx, nil, "")
	tc.Site.PagesBuilt = rc.SitePages
	return tc
}

func renderPages(pages []*content.Page, rc *RenderContext, reporter ProgressReporter) ([]string, error) {
	cfg := rc.Cfg
	mdOpts := content.MarkdownOptions{
		Unsafe:         cfg.Content.Markdown.Goldmark.UnsafeValue(),
		Typographer:    cfg.Content.Markdown.Goldmark.Typographer,
		TemplateTags:   cfg.Content.Markdown.Goldmark.TemplateTagsValue(),
		AutoHeadingID:  cfg.Content.Markdown.Goldmark.AutoHeadingIDValue(),
		CustomElements: cfg.Content.Markdown.Goldmark.CustomElementsValue(),
	}

	layoutsDir := resolveDir(cfg.ProjectRoot, cfg.Structure.Layouts)

	hooks, err := tmpl.DiscoverRenderHooks(layoutsDir)
	if err != nil {
		return nil, fmt.Errorf("render hook discovery: %w", err)
	}
	if len(hooks) > 0 && rc.Engine != nil {
		mdOpts.Hooks = hooks
		mdOpts.HookRenderer = func(source string, ctx map[string]interface{}) (string, error) {
			tpl, err := rc.Engine.Parse("_markup/hook", []byte(source))
			if err != nil {
				return "", err
			}
			out, err := tpl.Render(ctx)
			if err != nil {
				return "", err
			}
			return string(out), nil
		}
	}

	mdOptsForGoldmark := mdOpts
	mdOptsForGoldmark.AutoHeadingID = true
	if rc.Goldmark == nil {
		rc.Goldmark = content.CreateGoldmark(mdOptsForGoldmark)
	}
	md := rc.Goldmark

	var rendered []string

	for i, page := range pages {
		var pageStart time.Time
		if reporter != nil {
			pageStart = time.Now()
		}
		body := page.Body

		ext := filepath.Ext(page.RelPath)
		var html []byte
		var err error
		var markdown markdownFunc // for contentError
		switch ext {
		case ".md":
			var toc []content.TOCEntry
			html, toc, err = content.RenderMarkdownAt(body, md, page.BodyLine)
			if err != nil {
				err = markdownError(layoutsDir, err)
			} else if cfg.Content.Markdown.TOCValue() {
				page.TOC = toc
			}
		case ".txt":
			html, err = content.RenderText(body)
		default:
			html = body
		}
		if err != nil {
			return nil, contentError(page, nil, nil, fmt.Errorf("content transformation: %s: %w", page.RelPath, err))
		}

		if ext == ".md" {
			html = escapeTemplateTagsInCode(html)
			markdown = func(body []byte) (rendered, hooked []byte, err error) {
				opts := mdOptsForGoldmark
				if opts.HookRenderer != nil {
					opts.HookRenderer = func(source string, ctx map[string]interface{}) (string, error) {
						hooked = fmt.Append(hooked, ctx)
						return mdOpts.HookRenderer(source, ctx)
					}
				}
				html, _, err := content.RenderMarkdownAt(body, content.CreateGoldmark(opts), page.BodyLine)
				return escapeTemplateTagsInCode(html), hooked, err
			}
		}

		if hasTemplateSyntax(html) {
			tc := rc.templateContext(page)
			tc.Content = string(html)
			ctx := tc.ToMap()
			if page.SourcePath != "" {
				ctx["_contentDir"] = filepath.Dir(page.SourcePath)
				contentRoot := resolveDir(cfg.ProjectRoot, cfg.Structure.Content)
				ctx["_contentRoot"] = contentRoot
			}
			if rc.Engine != nil {
				tpl, err := rc.Engine.Parse(page.RelPath, html)
				if err != nil {
					return nil, contentError(page, html, markdown, fmt.Errorf("template rendering: %w", err))
				}
				rendered, err := tpl.Render(ctx)
				if err != nil {
					err = contentError(page, html, markdown, fmt.Errorf("template rendering: %w", err))
					return nil, rc.withValues(page, string(html), false, err)
				}
				html = rendered
			} else {
				result, err := tmpl.RenderTemplate(string(html), page.RelPath, ctx)
				if err != nil {
					err = contentError(page, html, markdown, fmt.Errorf("template rendering: %w", err))
					return nil, rc.withValues(page, string(html), false, err)
				}
				html = []byte(result)
			}
		}

		page.SetRenderedBody(html)
		rendered = append(rendered, page.RelPath)
		if reporter != nil {
			reportUpdate(reporter, i+1, page.RelPath, time.Since(pageStart))
		}
	}

	return rendered, nil
}

// renderedContentKey returns the key to use in RenderedContent for a page.
// Regular pages use RelPath; generated pages (taxonomy, paginated) use URL.
func renderedContentKey(page *content.Page) string {
	_, hasPaginationCtx := page.FrontMatter["_paginationCtx"]
	_, hasPagination := page.FrontMatter["pagination"]
	if (hasPaginationCtx || hasPagination) && page.URL != "" {
		return page.URL
	}
	if page.RelPath == "" && page.URL != "" {
		return page.URL
	}
	return page.RelPath
}

// copyFrontMatter creates a shallow copy of front matter.
func copyFrontMatter(fm map[string]interface{}) map[string]interface{} {
	result := make(map[string]interface{}, len(fm))
	for k, v := range fm {
		result[k] = v
	}
	return result
}

// namesLayout reports whether the page names a layout, using the same test as
// tmpl.ResolveLayout: a non-empty string in front matter or the _data.yaml
// cascade. layout: "" names no layout, so like a page with no layout key it
// falls back to the automatic chain (issue #1296).
func namesLayout(page *content.Page) bool {
	name, ok := page.FrontMatter["layout"].(string)
	return ok && name != ""
}

// interpolateFrontMatter resolves template tags in string-valued front matter
// fields for single-item paginated virtual pages. A field that fails to parse
// or render fails the build (issue #1294). Fields are visited in key order so
// the same site always reports the same field first.
func interpolateFrontMatter(vp *content.Page, asVar string, item interface{}, engine tmpl.TemplateEngine) error {
	skipKeys := map[string]bool{
		"permalink": true, "layout": true, "pagination": true,
	}
	ctx := map[string]interface{}{asVar: item}
	keys := make([]string, 0, len(vp.FrontMatter))
	for k := range vp.FrontMatter {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s, ok := vp.FrontMatter[k].(string)
		if !ok || (!strings.Contains(s, "{{") && !strings.Contains(s, "{%")) {
			continue
		}
		if skipKeys[k] || strings.HasPrefix(k, "_pagination") {
			continue
		}
		if engine != nil {
			tpl, err := engine.Parse("_fm_"+k, []byte(s))
			if err != nil {
				return fmt.Errorf("front matter interpolation for %s field %q: %w", vp.RelPath, k, err)
			}
			out, err := tpl.Render(ctx)
			if err != nil {
				return fmt.Errorf("front matter interpolation for %s field %q: %w", vp.RelPath, k, err)
			}
			vp.FrontMatter[k] = html.UnescapeString(strings.TrimSpace(string(out)))
		} else {
			vp.FrontMatter[k] = strings.TrimSpace(pagination.RenderSimpleLiquid(s, asVar, item))
		}
	}
	return nil
}

// codeBlockPattern matches <code> elements (including those with attributes).
// The non-greedy .*? matches to the first </code>, so nested <code> tags would
// not be handled correctly. This is fine because goldmark does not produce
// nested <code> elements — inline code and fenced code blocks each emit a
// single <code>…</code> pair.
var codeBlockPattern = regexp.MustCompile(`(?s)<code[^>]*>.*?</code>`)

// escapeTemplateTagsInCode replaces {{ }}, {% %} inside <code> elements with
// HTML entities so Liquid won't process them. This preserves template syntax
// examples in code fences for display purposes.
func escapeTemplateTagsInCode(html []byte) []byte {
	return codeBlockPattern.ReplaceAllFunc(html, func(match []byte) []byte {
		s := string(match)
		s = strings.ReplaceAll(s, "{{", "&#123;&#123;")
		s = strings.ReplaceAll(s, "}}", "&#125;&#125;")
		s = strings.ReplaceAll(s, "{%", "&#123;%")
		s = strings.ReplaceAll(s, "%}", "%&#125;")
		return []byte(s)
	})
}

// hasTemplateSyntax checks if content contains Liquid template tags.
func hasTemplateSyntax(body []byte) bool {
	return bytes.Contains(body, []byte("{{")) || bytes.Contains(body, []byte("{%"))
}

// combinedSiteData builds the site data map expected by BuildTemplateContext,
// combining config-level fields (title, baseURL) with data/ directory files.
func combinedSiteData(cfg *config.Config, siteData map[string]interface{}) map[string]interface{} {
	m := map[string]interface{}{
		"title":   cfg.Title,
		"baseURL": cfg.BaseURL,
	}
	if siteData != nil {
		m["data"] = siteData
	}
	return m
}

// combinedSiteDataForPage returns site data with language-specific overrides
// when i18n is active. Falls back to combinedSiteData for single-language builds.
func combinedSiteDataForPage(cfg *config.Config, siteData map[string]interface{}, langContexts []i18n.LanguageContext, page *content.Page) map[string]interface{} {
	m := combinedSiteData(cfg, siteData)
	if len(langContexts) == 0 || page == nil {
		return m
	}
	langCode, _ := page.FrontMatter["lang"].(string)
	if langCode == "" {
		return m
	}
	for _, lc := range langContexts {
		if lc.Code == langCode {
			m["language"] = i18n.LanguageData(lc)
			m["title"] = i18n.LanguageSiteTitle(cfg.Title, cfg.Languages[langCode])
			break
		}
	}
	return m
}

// formatOutputPath computes the output path for a non-HTML format by replacing
// the .html extension with the format extension (e.g., "blog/post/index.json").
func formatOutputPath(htmlPath string, format string) string {
	return strings.TrimSuffix(htmlPath, ".html") + "." + format
}

// otherFormats returns the output paths of a page's formats besides HTML, and
// whether a build writes them. A page without a layout, such as layout: false,
// gets none: both builds skip them with the layout.
func otherFormats(page *content.Page, layoutsDir string, permalinkCfg map[string]string) (paths []string, written bool) {
	if !pageHasNonHTMLOutput(page) {
		return nil, false
	}
	outPath := output.ComputeOutputPath(page.URL)
	for _, format := range page.Outputs {
		if format != "html" {
			paths = append(paths, formatOutputPath(outPath, format))
		}
	}
	layoutPath, err := tmpl.ResolveLayout(page, layoutsDir, permalinkCfg)
	return paths, err == nil && layoutPath != ""
}

// renderPageFormats renders additional output formats for a page (spec §1e).
// For each non-HTML format in page.Outputs, resolves a format-specific layout,
// renders through it, and stores the result in page.FormatBodies.
// Returns a build error if a declared format has no matching layout.
func renderPageFormats(page *content.Page, layoutsDir string, rc *RenderContext) error {
	if !pageHasNonHTMLOutput(page) {
		return nil
	}
	page.FormatBodies = make(map[string][]byte)
	for _, format := range page.Outputs {
		if format == "html" {
			continue
		}
		fmtLayoutPath, err := tmpl.ResolveLayoutForFormat(page, layoutsDir, format, rc.PermalinkCfg)
		if err != nil {
			return pageError(page, fmt.Errorf("no %s layout found for %s: %w", format, page.RelPath, err))
		}
		fmtTpl, err := parseLayout(fmtLayoutPath, rc.Engine, rc.LayoutCache)
		if err != nil {
			return layoutError(page, fmtLayoutPath, fmt.Errorf("format layout: %w", err))
		}
		fmtCtx := rc.templateContext(page).ToMap()
		fmtCtx["content"] = page.HTML()
		fmtResult, err := fmtTpl.Render(fmtCtx)
		if err != nil {
			return rc.layoutRenderError(page, fmtLayoutPath, fmt.Errorf("rendering format layout %s: %w", fmtLayoutPath, err))
		}
		page.FormatBodies[format] = fmtResult
	}
	return nil
}

// renderPageThroughLayouts resolves the layout chain for a page, strips front
// matter from each layout, and renders inside-out. Updates page.RenderedBody
// and tracks all layouts in templateUsage for cache invalidation.
func renderPageThroughLayouts(page *content.Page, layoutPath, layoutsDir string, rc *RenderContext) error {
	chain, err := tmpl.ResolveLayoutChain(layoutPath, layoutsDir)
	if err != nil {
		return pageError(page, fmt.Errorf("layout chain for %s: %w", page.RelPath, err))
	}

	for _, lp := range chain {
		rc.trackLayout(page.RelPath, lp)
	}

	for _, lp := range chain {
		tpl, err := parseLayout(lp, rc.Engine, rc.LayoutCache)
		if err != nil {
			return layoutError(page, lp, err)
		}

		ctx := rc.templateContext(page).ToMap()
		ctx["content"] = page.HTML()
		layoutResult, err := tpl.Render(ctx)
		if err != nil {
			return rc.layoutRenderError(page, lp, fmt.Errorf("rendering layout %s: %w", lp, err))
		}
		page.SetRenderedBody(layoutResult)
	}

	return nil
}

// trackLayout records that the page with this source path uses a layout, so an
// edit to the layout renders the page again. The taxonomy pages have no source
// path, and share taxonomyPagesKey.
func (rc *RenderContext) trackLayout(relPath, layoutPath string) {
	if rc.TemplateUsage == nil {
		return
	}
	tracked := filepath.ToSlash(filepath.Clean(layoutPath))
	if rel, err := filepath.Rel(rc.Cfg.ProjectRoot, layoutPath); err == nil {
		tracked = filepath.ToSlash(rel)
	}
	rc.TemplateUsage[relPath] = append(rc.TemplateUsage[relPath], tracked)
}

func parseLayout(path string, engine tmpl.TemplateEngine, layoutCache map[string]tmpl.Template) (tmpl.Template, error) {
	if layoutCache != nil {
		if cached, ok := layoutCache[path]; ok {
			return cached, nil
		}
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading layout %s: %w", path, err)
	}
	stripped := tmpl.StripLayoutFrontMatter(string(content))
	tpl, err := engine.Parse(path, []byte(stripped))
	if err != nil {
		return nil, fmt.Errorf("parsing layout %s: %w", path, err)
	}
	if layoutCache != nil {
		layoutCache[path] = tpl
	}
	return tpl, nil
}
