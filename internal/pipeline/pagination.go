package pipeline

import (
	"fmt"
	"log"
	"strings"

	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/pagination"
	"github.com/zeroedin/alloy/internal/permalink"
	tmpl "github.com/zeroedin/alloy/internal/template"
)

// processPagination detects pages with pagination: front matter, resolves
// data sources, and generates virtual or paginated pages. Original paginated
// pages are replaced by their expanded set. It returns the first front-matter
// interpolation error, which fails the build (issue #1294).
//
// langPrefix is the OutputPrefix of the pages' language. A page's own URL has
// it already, and one from a permalink template gets it here (issue #1658).
func processPagination(pages []*content.Page, cfg *config.Config, siteData map[string]interface{}, collectionsCtx map[string]interface{}, engine tmpl.TemplateEngine, langPrefix string) ([]*content.Page, error) {
	var result []*content.Page
	for _, page := range pages {
		paginationRaw, ok := page.FrontMatter["pagination"]
		if !ok {
			result = append(result, page)
			continue
		}
		paginationMap, ok := paginationRaw.(map[string]interface{})
		if !ok {
			result = append(result, page)
			continue
		}

		dataRef, _ := paginationMap["data"].(string)
		if dataRef == "" {
			result = append(result, page)
			continue
		}

		// Resolve data source — siteData is already the raw data map
		resolved, err := pagination.ResolveDataSource(dataRef, siteData, collectionsCtx)
		if err != nil {
			log.Printf("warning: pagination data source %q: %v", dataRef, err)
			result = append(result, page)
			continue
		}

		perPage := paginationPerPage(paginationMap)
		asVar, _ := paginationMap["as"].(string)
		if asVar == "" {
			asVar = "item"
		}

		// Check if each item's page has its URL from a template (virtual page
		// generation)
		permalinkStr := itemPermalink(page.FrontMatter)

		var contexts []pagination.PaginationContext
		var paths []string

		if permalinkStr != "" {
			// Wrap the base permalink renderer with *ordered.Map conversion
			// so data fields resolve with dot syntax (member.slug).
			baseRenderer := newPermalinkRenderer(engine)
			var renderer pagination.TemplateRenderer = func(source string, ctx map[string]interface{}) (string, error) {
				url, err := baseRenderer(source, convertOrderedMaps(ctx))
				if err != nil {
					return "", err
				}
				url = strings.TrimSpace(url)
				if url == "" {
					return "", fmt.Errorf("template permalink %q rendered to empty string for %s", source, page.RelPath)
				}
				if err := permalink.CheckPath(url); err != nil {
					return "", err
				}
				// A page a plugin adds has its URLs as the plugin wrote them.
				if langPrefix == "" || page.Origin != "" {
					return url, nil
				}
				return withLanguagePrefix(url, langPrefix), nil
			}
			contexts, paths, err = pagination.PaginateWithTemplatePermalink(resolved, permalinkStr, asVar, renderer)
			if err != nil {
				return nil, permalinkError(page, fmt.Errorf("pagination for %s: %w", page.RelPath, err))
			}
		} else {
			basePath := page.URL
			if basePath == "" {
				basePath = permalink.DefaultFromPath(page.RelPath)
			}
			pathSegment := cfg.Pagination.Path
			contexts, paths, err = pagination.Paginate(resolved, perPage, basePath, pathSegment)
		}
		if err != nil {
			log.Printf("warning: pagination for %s: %v", page.RelPath, err)
			result = append(result, page)
			continue
		}

		// Generate virtual pages from pagination contexts
		for i, pctx := range contexts {
			vp := &content.Page{
				RelPath:     page.RelPath,
				Body:        page.Body,
				BodyLine:    page.BodyLine,
				FrontMatter: copyFrontMatter(page.FrontMatter),
				Section:     page.Section,
				URL:         paths[i],
				Layout:      page.Layout,
				Kind:        "page",
				Origin:      page.Origin,
				Outputs:     page.Outputs,
			}
			// An alias is one URL, so only the first page has it (issue #1669).
			if i == 0 {
				vp.Aliases = page.Aliases
			}
			vp.PaginatedFrom = page.SourcePath
			vp.PageNumber = pctx.PageNumber
			// Store pagination context for top-level template injection.
			// Keys prefixed with "_pagination" are hoisted by buildTemplateContext
			// to the top level (not nested under page.*) per spec §1c.
			vp.FrontMatter["_paginationCtx"] = map[string]interface{}{
				"pageNumber":   pctx.PageNumber,
				"totalPages":   pctx.TotalPages,
				"previousPage": pctx.PreviousPage,
				"nextPage":     pctx.NextPage,
				"first":        pctx.First,
				"last":         pctx.Last,
				"items":        pctx.Items,
			}
			vp.FrontMatter["_paginationAs"] = asVar
			// Make the data items available under the 'as' variable name.
			// Convert *ordered.Map items to map[string]interface{} so templates
			// can access fields via dot syntax.
			if perPage == 1 && len(pctx.Items) == 1 {
				item := convertOrderedValue(pctx.Items[0])
				vp.FrontMatter["_paginationData"] = item
				if err := interpolateFrontMatter(vp, asVar, item, engine); err != nil {
					return nil, frontMatterTemplateError(vp, err)
				}
			} else {
				converted := make([]interface{}, len(pctx.Items))
				for ci, item := range pctx.Items {
					converted[ci] = convertOrderedValue(item)
				}
				vp.FrontMatter["_paginationData"] = converted
			}
			// Each page gets its slug, so lists of pages have it (issue
			// #1569). A page whose URL comes from its own permalink template
			// has its front matter interpolated for its one item, so its
			// slug comes from there. Any other page has the source page's
			// URL, so it keeps the source page's slug.
			switch {
			case permalinkStr != "" && len(pctx.Items) == 1:
				vp.Slug = permalink.ResolveSlug(vp)
			case page.Slug != "":
				vp.Slug = page.Slug
			default:
				vp.Slug = permalink.ResolveSlug(vp)
			}
			// Keep the page's own summary, as rendered for this item, so page
			// lists show it like the page's own context does (issue #1267).
			if page.Summary != "" {
				if s, ok := vp.FrontMatter["summary"].(string); ok {
					vp.Summary = s
				}
			}
			result = append(result, vp)
		}
	}
	return result, nil
}

// itemPermalink returns the permalink template in frontMatter when pagination
// makes one page per item with it, and "" when it doesn't.
func itemPermalink(frontMatter map[string]interface{}) string {
	pagination, _ := frontMatter["pagination"].(map[string]interface{})
	template, _ := frontMatter["permalink"].(string)
	if data, _ := pagination["data"].(string); data == "" || paginationPerPage(pagination) != 1 || !strings.Contains(template, "{{") {
		return ""
	}
	return template
}

// paginationPerPage returns how many items a page gets with the front matter
// pagination: 1 when it doesn't say.
func paginationPerPage(pagination interface{}) int {
	switch n := fieldOf(pagination, "perPage").(type) {
	case int:
		return max(n, 1)
	case float64:
		return max(int(n), 1)
	}
	return 1
}
