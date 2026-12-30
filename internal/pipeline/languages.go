package pipeline

import (
	"path/filepath"
	"strings"

	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/i18n"
	"github.com/zeroedin/alloy/internal/permalink"
	"github.com/zeroedin/alloy/internal/static"
)

// siteBatch is what a build makes on its own: one language's pages, with their
// collections and taxonomies, or the whole site when it's built without
// languages. Build and BuildIncremental share it (issue #1823).
type siteBatch struct {
	*batchContext
	pages    []*content.Page
	toRender []*content.Page // the pages that an incremental rebuild renders
	paged    []pagedItems

	lang *i18n.LanguageContext // nil when the site is built without languages
}

// newSiteBatches returns an empty batch for each language in langs, which is
// from i18n.SiteLanguages, or one for the whole site.
func newSiteBatches(langs []i18n.LanguageContext) []*siteBatch {
	if langs == nil {
		return []*siteBatch{{}}
	}
	batches := make([]*siteBatch, len(langs))
	for i := range langs {
		batches[i] = &siteBatch{lang: &langs[i]}
	}
	return batches
}

// discover finds the batch's pages, and returns the other files that a build
// copies. A language has its own folder in contentDir. Its pages have the
// language in "lang" and in front of their RelPath, which is how their
// translations are found; without languages, neither is set.
func (b *siteBatch) discover(contentDir string, formats []string) ([]static.PlannedCopy, error) {
	if b.lang != nil {
		contentDir = filepath.Join(contentDir, b.lang.Code)
	}
	pages, files, err := content.DiscoverWithPassthrough(contentDir, formats)
	if err != nil {
		return nil, err
	}
	if b.lang != nil {
		for _, page := range pages {
			page.FrontMatter["lang"] = b.lang.Code
			page.RelPath = b.lang.Code + "/" + page.RelPath
		}
	}
	b.pages = pages
	return planContentFiles(contentDir, b.urlPrefix(), files), nil
}

// urlPrefix is what the batch's URLs start with, after the first slash.
func (b *siteBatch) urlPrefix() string {
	if b.lang == nil {
		return ""
	}
	return i18n.OutputPrefix(b.lang.Code, b.lang.Root)
}

// pageURL works out the URL of a page of the batch, with the data of the
// page's own folders, so nested _data.yaml permalink patterns are respected
// (issue #910).
func (b *siteBatch) pageURL(page *content.Page, ps *PipelineState, renderer permalink.PermalinkRenderer) (string, error) {
	if b.lang == nil {
		return resolvePagePermalink(page, ps, renderer)
	}
	// Strip the language from RelPath so the permalink resolver doesn't double
	// it (e.g., /es/es/about/). The cascade lookup must use the original
	// RelPath so language-specific _data.yaml entries are found (issue #914).
	origRelPath := page.RelPath
	page.RelPath = strings.TrimPrefix(page.RelPath, b.lang.Code+"/")
	url, err := resolvePagePermalink(page, ps, renderer, origRelPath)
	page.RelPath = origRelPath
	return withLanguagePrefix(url, b.urlPrefix()), err
}

// prepare applies the data of the pages' folders, lets plugins add pages, and
// makes the lists of pages.
func (b *siteBatch) prepare(cfg *config.Config, ps *PipelineState, permalinkCfg map[string]string) (err error) {
	b.pages, b.batchContext, err = applyBatchContext(b.pages, cfg, ps, permalinkCfg)
	return err
}

// paginate makes the pages of each page with pagination.
func (b *siteBatch) paginate(cfg *config.Config, ps *PipelineState) (err error) {
	b.pages, err = processPagination(b.pages, cfg, ps.SiteData, b.Collections, ps.Engine, b.urlPrefix())
	b.paged = collectionPagination(b.pages) // before the hooks copy the items (issue #1385)
	return err
}

// renderContext returns site with the batch's collections and taxonomies.
func (b *siteBatch) renderContext(site RenderContext) *RenderContext {
	site.CollectionsCtx, site.TaxonomiesCtx = b.Collections, b.TaxonomiesCtx
	return &site
}

// allBatchPages returns the pages of every batch, in order.
func allBatchPages(batches []*siteBatch) []*content.Page {
	var pages []*content.Page
	for _, b := range batches {
		pages = append(pages, b.pages...)
	}
	return pages
}

// languageCodes returns the codes of langs, and nil for none.
func languageCodes(langs []i18n.LanguageContext) []string {
	var codes []string
	for _, lc := range langs {
		codes = append(codes, lc.Code)
	}
	return codes
}
