package collection

import (
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/permalink"
)

// TaxonomyCollection represents a taxonomy with its terms and pages.
type TaxonomyCollection struct {
	Name  string
	Terms map[string][]*content.Page
}

// TaxonomyTerm represents a single taxonomy term with metadata.
type TaxonomyTerm struct {
	Name  string
	Slug  string
	URL   string
	Pages []*content.Page
}

// BuildTaxonomies creates taxonomy collections from page front matter.
// Only taxonomy keys declared in taxonomyCfg are collected.
func BuildTaxonomies(pages []*content.Page, taxonomyCfg map[string]*config.TaxonomyConfig) map[string]*TaxonomyCollection {
	taxonomies := make(map[string]*TaxonomyCollection)

	for taxName := range taxonomyCfg {
		tc := &TaxonomyCollection{
			Name:  taxName,
			Terms: make(map[string][]*content.Page),
		}

		for _, page := range pages {
			vals, ok := page.FrontMatter[taxName]
			if !ok {
				continue
			}
			arr, ok := vals.([]interface{})
			if !ok {
				continue
			}
			for _, v := range arr {
				term, ok := v.(string)
				if !ok {
					continue
				}
				tc.Terms[term] = append(tc.Terms[term], page)
			}
		}

		// Each term's pages, newest first, whatever their section
		// (issue #1418).
		for term, termPages := range tc.Terms {
			tc.Terms[term] = SortPages(termPages, "date", "desc")
		}

		taxonomies[taxName] = tc
	}

	return taxonomies
}

// GenerateTaxonomyPages creates the virtual index and term pages for a taxonomy.
// Their URLs are clean, except one that leaves the output directory: that one
// stops the build before it uses these pages (issue #1773).
func GenerateTaxonomyPages(taxonomy *TaxonomyCollection, cfg *config.TaxonomyConfig) []*content.Page {
	if !cfg.ShouldRender() {
		return nil
	}

	var pages []*content.Page

	// Determine permalink pattern
	permalinkPattern := cfg.Permalink
	if permalinkPattern == "" {
		// Default: /<taxonomy-name>/:slug/
		permalinkPattern = "/" + taxonomy.Name + "/:slug/"
	}

	// Index page at /<taxonomy-name>/
	indexURL, _ := permalink.Clean("/" + taxonomy.Name + "/")
	// Each taxonomy page has its slug, the one its URL uses, so lists of
	// pages have it too (issue #1569).
	indexPage := &content.Page{
		URL:  indexURL,
		Slug: taxonomy.Name,
		Kind: "taxonomy",
		FrontMatter: map[string]interface{}{
			"title": taxonomy.Name,
		},
	}
	if cfg.Layout != "" {
		indexPage.Layout = cfg.Layout
	}
	pages = append(pages, indexPage)

	// Per-term pages, by name, so that each build gives them in the same
	// order (issue #1814). BuildTaxonomyPageContext gives each its pages.
	for _, term := range slices.Sorted(maps.Keys(taxonomy.Terms)) {
		termSlug := slugify(term)
		termURL, _ := permalink.Clean(strings.ReplaceAll(permalinkPattern, ":slug", termSlug))

		termPage := &content.Page{
			URL:  permalink.FromRoot(termURL),
			Slug: termSlug,
			Kind: "taxonomy_term",
			FrontMatter: map[string]interface{}{
				"title": term,
			},
		}
		if cfg.Layout != "" {
			termPage.Layout = cfg.Layout
		}
		pages = append(pages, termPage)
	}

	return pages
}

// TaxonomyPageContext holds the template context for taxonomy page rendering.
// The template receives this as the "taxonomy" object.
type TaxonomyPageContext struct {
	// Term is the current term being rendered (empty for index pages).
	Term string
	// Terms is the list of all terms (for index pages).
	Terms []TaxonomyTerm
	// Pages is the list of pages for the current term (for term pages).
	Pages []*content.Page
}

// ToMap converts the context to a map with lowercase keys for reliable
// template access (avoids liquidgo acronym-mapping issues with struct fields).
func (ctx *TaxonomyPageContext) ToMap() map[string]interface{} {
	m := map[string]interface{}{
		"term": ctx.Term,
	}
	if ctx.Terms != nil {
		terms := make([]map[string]interface{}, len(ctx.Terms))
		for i, t := range ctx.Terms {
			termPages := make([]interface{}, len(t.Pages))
			for j, p := range t.Pages {
				termPages[j] = p.ToTemplateMap()
			}
			terms[i] = map[string]interface{}{
				"name":  t.Name,
				"slug":  t.Slug,
				"url":   t.URL,
				"pages": termPages,
			}
		}
		m["terms"] = terms
	}
	if ctx.Pages != nil {
		ctxPages := make([]interface{}, len(ctx.Pages))
		for i, p := range ctx.Pages {
			ctxPages[i] = p.ToTemplateMap()
		}
		m["pages"] = ctxPages
	}
	return m
}

// BuildTaxonomyPageContext creates the template context for a taxonomy page.
// For index pages (term=""), it provides Terms, without their URL: that's the
// one of the term's page, which can have a language's prefix (issue #1778).
// For term pages, it provides Pages.
func BuildTaxonomyPageContext(taxonomy *TaxonomyCollection, term string) *TaxonomyPageContext {
	if term == "" {
		// Index page: provide all terms
		var terms []TaxonomyTerm
		for termName, termPages := range taxonomy.Terms {
			terms = append(terms, TaxonomyTerm{
				Name:  termName,
				Slug:  slugify(termName),
				Pages: termPages,
			})
		}
		// Sort terms by name for deterministic output
		sort.Slice(terms, func(i, j int) bool {
			return terms[i].Name < terms[j].Name
		})
		return &TaxonomyPageContext{
			Term:  "",
			Terms: terms,
		}
	}

	// Term page: provide pages for the specific term
	termPages := taxonomy.Terms[term]
	return &TaxonomyPageContext{
		Term:  term,
		Pages: termPages,
	}
}

// DetectDuplicateTermSlugs returns the slugs that more than one term of the
// taxonomy has, in order: "C++" and "C" are both "c", so both claim the page
// /tags/c/. Slugs that only start the same way, such as "java" and
// "javascript", are different pages (issue #1623).
func DetectDuplicateTermSlugs(taxonomy *TaxonomyCollection) []string {
	terms := make(map[string]int)
	for term := range taxonomy.Terms {
		terms[slugify(term)]++
	}

	var duplicates []string
	for slug, n := range terms {
		// A term with no letters or digits, such as "🎉", has an empty slug:
		// its page would replace the taxonomy's own page, /tags/.
		if n > 1 || (slug == "" && len(terms) > 1) {
			duplicates = append(duplicates, slug)
		}
	}
	sort.Strings(duplicates)
	return duplicates
}

// nonAlphaNum matches any character that is not alphanumeric or a hyphen.
var nonAlphaNumTax = regexp.MustCompile(`-{2,}`)

// slugify converts a string to a URL-safe slug.
func slugify(s string) string {
	s = strings.ToLower(s)
	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == ' ' {
			return r
		}
		return -1
	}, s)
	s = strings.ReplaceAll(s, " ", "-")
	s = nonAlphaNumTax.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	return s
}
