package content

import "time"

// Page represents a single content file with its metadata and rendered output.
type Page struct {
	SourcePath   string
	RelPath      string
	Content      []byte
	FrontMatter  map[string]interface{}
	Body         []byte
	BodyLine     int // 1-based line in Content where Body starts (front matter offset)
	RenderedBody []byte
	OutputPath   string
	URL          string
	Date         time.Time
	Draft        bool
	PublishDate  *time.Time
	ExpiryDate   *time.Time
	Summary      string
	Layout       string
	Outputs      []string
	FormatBodies map[string][]byte // alternate format rendered bodies (e.g., "json" → rendered JSON)
	Aliases      []string
	Permalink    string
	Slug         string
	Section      string
	Kind         string // "page", "taxonomy", "taxonomy_term", "home", "section"
	Collection   string
	Translations []*Page
	Pagination   *PaginationFrontMatter
	Bundle       bool
	BundleAssets []string
	TOC          []TOCEntry
	Dependencies []string // nil = untracked (always re-render); non-nil = tracked source file deps
	// PaginatedFrom is the SourcePath of the page that pagination made this
	// one from, which has no SourcePath itself (issue #1542).
	PaginatedFrom string
	// PageNumber is the page's number among the pages that pagination made
	// from the same source, from 1. 0 for a page without pagination.
	PageNumber int
	// Origin is the file to edit to change a page that has no content file
	// of its own, from the project root with forward slashes: for a page a
	// plugin added, that plugin's file (issue #1557).
	Origin      string
	renderedStr string
}

// SetRenderedBody updates RenderedBody and clears the cached HTML string.
func (p *Page) SetRenderedBody(b []byte) {
	p.RenderedBody = b
	p.renderedStr = ""
}

// SetRenderedHTML stores both RenderedBody (as []byte) and the cached HTML
// string simultaneously, avoiding the string→[]byte→string round-trip that
// SetRenderedBody([]byte(html)) triggers. The pipeline uses this when applying
// hook results back, where the source is already a Go string from QuickJS
// GetPropertyStr().String() (issue #1185).
func (p *Page) SetRenderedHTML(s string) {
	p.RenderedBody = []byte(s)
	p.renderedStr = s
}

// ReleaseRenderedBody frees all rendered output data to reduce peak memory.
// Nils RenderedBody, clears the cached HTML string, and nils FormatBodies.
// Safe to call multiple times and on pages with nil fields (issue #1107).
func (p *Page) ReleaseRenderedBody() {
	p.RenderedBody = nil
	p.renderedStr = ""
	p.FormatBodies = nil
}

// HTML returns the string conversion of RenderedBody, caching the result
// so subsequent calls avoid redundant []byte→string allocations.
func (p *Page) HTML() string {
	if p.renderedStr == "" && len(p.RenderedBody) > 0 {
		p.renderedStr = string(p.RenderedBody)
	}
	return p.renderedStr
}

// ToTemplateMap converts a Page to a map with lowercase keys for reliable
// Liquid template access. Struct fields (URL, Date, etc.) are merged on top
// of FrontMatter so templates can use {{ page.title }}, {{ page.url }}, etc.
func (p *Page) ToTemplateMap() map[string]interface{} {
	m := make(map[string]interface{}, len(p.FrontMatter)+6)
	for k, v := range p.FrontMatter {
		m[k] = v
	}
	if p.URL != "" {
		m["url"] = p.URL
	}
	if !p.Date.IsZero() {
		m["date"] = p.Date
	}
	// Summary is the page's own front-matter summary (issue #1267).
	if p.Summary != "" {
		m["summary"] = p.Summary
	}
	if p.Section != "" {
		m["collection"] = p.Section
	}
	// A front matter slug wins over p.Slug: a content hook can change it
	// after p.Slug was worked out (issue #1569).
	if s := SlugText(m["slug"]); s != "" {
		m["slug"] = s
	} else if p.Slug != "" {
		m["slug"] = p.Slug
	}
	return m
}

// PaginationFrontMatter holds pagination settings from front matter.
type PaginationFrontMatter struct {
	Data    string `yaml:"data" json:"data"`
	PerPage int    `yaml:"perPage" json:"perPage"`
	As      string `yaml:"as" json:"as"`
}
