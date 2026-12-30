package pipeline

import (
	"fmt"
	"maps"
	"slices"

	"github.com/zeroedin/alloy/internal/collection"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/i18n"
	tmpl "github.com/zeroedin/alloy/internal/template"
)

// taxonomyPagesKey is what the taxonomy pages' layouts are recorded under, for
// all taxonomies and languages. No page has such a source path.
const taxonomyPagesKey = "(taxonomy pages)"

// generateTaxonomyPages renders the pages of every taxonomy, in order of the
// taxonomies' names. The sitemap keeps that order, and an error names the first
// taxonomy that has it (issue #1814).
func generateTaxonomyPages(taxonomies map[string]*collection.TaxonomyCollection, layoutsDir string, rc *RenderContext, langCtx *i18n.LanguageContext) ([]*content.Page, error) {
	cfg := rc.Cfg
	names := slices.Sorted(maps.Keys(taxonomies))
	for _, taxName := range names {
		tc := taxonomies[taxName]
		taxCfg := cfg.Taxonomies[taxName]
		if taxCfg != nil && !taxCfg.ShouldRender() {
			continue
		}
		dupes := collection.DetectDuplicateTermSlugs(tc)
		if len(dupes) > 0 {
			return nil, fmt.Errorf("taxonomy %q has duplicate term slugs: %v", taxName, dupes)
		}
	}

	var urlPrefix string
	var langCode string
	if langCtx != nil {
		urlPrefix = i18n.OutputPrefix(langCtx.Code, langCtx.Root)
		langCode = langCtx.Code
	}

	var result []*content.Page
	for _, taxName := range names {
		tc := taxonomies[taxName]
		taxCfg := cfg.Taxonomies[taxName]
		if !taxCfg.ShouldRender() {
			continue
		}
		layoutPath, err := tmpl.ResolveTaxonomyLayout(taxName, taxCfg.Layout, layoutsDir)
		if err != nil {
			return nil, fmt.Errorf("taxonomy %q layout: %w", taxName, err)
		}
		rc.trackLayout(taxonomyPagesKey, layoutPath)
		tpl, err := parseLayout(layoutPath, rc.Engine, rc.LayoutCache)
		if err != nil {
			return nil, layoutError(&content.Page{}, layoutPath, fmt.Errorf("taxonomy %q layout: %w", taxName, err))
		}

		taxPages := collection.GenerateTaxonomyPages(tc, taxCfg)
		termURLs := make(map[string]string, len(tc.Terms))
		for _, taxPage := range taxPages {
			if langCode != "" {
				taxPage.FrontMatter["lang"] = langCode
				taxPage.URL = withLanguagePrefix(taxPage.URL, urlPrefix)
			}
			if taxPage.Kind == "taxonomy_term" {
				termURLs[pageTerm(taxPage)] = taxPage.URL
			}
		}

		for _, taxPage := range taxPages {
			ctx := rc.templateContext(taxPage).ToMap()
			taxCtx := collection.BuildTaxonomyPageContext(tc, pageTerm(taxPage))
			for i, term := range taxCtx.Terms {
				taxCtx.Terms[i].URL = termURLs[term.Name]
			}
			ctx["taxonomy"] = taxCtx.ToMap()
			ctx["content"] = ""
			out, err := tpl.Render(ctx)
			if err != nil {
				return nil, rc.layoutRenderError(taxPage, layoutPath, fmt.Errorf("rendering taxonomy page %s: %w", taxPage.URL, err))
			}
			taxPage.SetRenderedBody(out)
			if err := renderPageFormats(taxPage, layoutsDir, rc); err != nil {
				return nil, err
			}
			result = append(result, taxPage)
		}
	}
	return result, nil
}

// pageTerm returns the term that a taxonomy's page is for, "" for its index.
func pageTerm(taxPage *content.Page) string {
	if taxPage.Kind != "taxonomy_term" {
		return ""
	}
	term, _ := taxPage.FrontMatter["title"].(string)
	return term
}
