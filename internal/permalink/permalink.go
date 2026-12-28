package permalink

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/links"
	"github.com/zeroedin/alloy/internal/sitetime"
)

// PermalinkRenderer renders a template permalink string with a page context.
type PermalinkRenderer func(source string, ctx map[string]interface{}) (string, error)

// Resolve computes the output URL for a page using config patterns and front matter overrides.
// When a front matter permalink contains {{ }}, it is rendered through the provided renderer.
// Token syntax and template syntax are mutually exclusive — when {{ is detected, tokens
// like :year and :slug are not resolved.
func Resolve(pattern string, page *content.Page, renderers ...PermalinkRenderer) (string, error) {
	// Check for permalink: false
	if val, ok := page.FrontMatter["permalink"]; ok {
		if b, ok := val.(bool); ok && !b {
			return "", nil
		}
		if s, ok := val.(string); ok && s != "" {
			if ContainsLiquidTags(s) {
				return renderTemplatePermalink(s, page, renderers)
			}
			return s, nil
		}
	}

	result := ResolveTokens(pattern, page)
	return result, nil
}

// ResolveTokens performs fast token replacement on a permalink pattern.
func ResolveTokens(pattern string, page *content.Page) string {
	result := pattern
	// The date tokens show the page's date in the site's zone (issue #1553).
	date := sitetime.In(page.Date)

	// :year - 4-digit year from page date
	if strings.Contains(result, ":year") {
		year := fmt.Sprintf("%04d", date.Year())
		result = strings.ReplaceAll(result, ":year", year)
	}

	// :month - 2-digit month
	if strings.Contains(result, ":month") {
		month := fmt.Sprintf("%02d", int(date.Month()))
		result = strings.ReplaceAll(result, ":month", month)
	}

	// :day - 2-digit day
	if strings.Contains(result, ":day") {
		day := fmt.Sprintf("%02d", date.Day())
		result = strings.ReplaceAll(result, ":day", day)
	}

	// :slug - slugified title, or filename, or front matter slug
	if strings.Contains(result, ":slug") {
		slug := ResolveSlug(page)
		result = strings.ReplaceAll(result, ":slug", slug)
	}

	// :section - top-level directory
	if strings.Contains(result, ":section") {
		result = strings.ReplaceAll(result, ":section", page.Section)
	}

	// :filename - source filename without extension
	if strings.Contains(result, ":filename") {
		filename := filenameWithoutExt(page.RelPath)
		result = strings.ReplaceAll(result, ":filename", filename)
	}

	// :title - raw title from front matter (not slugified)
	if strings.Contains(result, ":title") {
		title := ""
		if t, ok := page.FrontMatter["title"].(string); ok {
			title = t
		}
		result = strings.ReplaceAll(result, ":title", title)
	}

	return result
}

// ErrNotPath is the error for a permalink that isn't a path on this site.
var ErrNotPath = errors.New("must be a path")

// CheckPath returns ErrNotPath, with the reason, for a permalink that a
// browser would take for an address on another site (issue #1672).
func CheckPath(permalink string) error {
	permalink = strings.TrimSpace(permalink)
	start := ""
	if scheme, _, ok := links.CutScheme(permalink); ok {
		start = permalink[:len(scheme)+1]
	} else if strings.HasPrefix(permalink, "//") {
		start = "//"
	} else {
		return nil
	}
	return fmt.Errorf("permalink %q %w, such as \"/about/\": %q at its start makes it an address on another site", permalink, ErrNotPath, start)
}

// ErrOutside is the error for a URL that goes above the site's root.
var ErrOutside = errors.New("writes outside the output directory")

// Clean returns url without its "." and ".." parts: /x/../about/ is /about/.
// It returns url as it is, with ErrOutside, when a ".." goes above the root,
// where path.Clean would drop that ".." (issue #1773). A backslash separates
// parts too, as it does on Windows. A URL without such parts isn't changed.
func Clean(url string) (string, error) {
	parts := strings.FieldsFunc(url, isSeparator)
	if !slices.ContainsFunc(parts, isDots) {
		return url, nil
	}
	var kept []string
	for _, part := range parts {
		switch {
		case !isDots(part):
			kept = append(kept, part)
		case part == "..":
			if len(kept) == 0 {
				return url, fmt.Errorf("%q %w", url, ErrOutside)
			}
			kept = kept[:len(kept)-1]
		}
	}
	if len(kept) == 0 {
		return "/", nil
	}
	cleaned := "/" + strings.Join(kept, "/")
	if isDots(parts[len(parts)-1]) || isSeparator(rune(url[len(url)-1])) {
		cleaned += "/"
	}
	return cleaned, nil
}

// FromRoot returns url with a slash at its start, so that it's the same address
// on every page: about/ is /about/ (issue #1779). So is \about/, since a browser
// reads a backslash as a slash, and would look for /\about/ on another site. An
// empty URL, of a page that isn't written, stays empty.
func FromRoot(url string) string {
	if url == "" || strings.HasPrefix(url, "/") {
		return url
	}
	return "/" + strings.TrimLeft(url, `\/`)
}

func isSeparator(r rune) bool { return r == '/' || r == '\\' }

func isDots(part string) bool { return part == "." || part == ".." }

// ContainsLiquidTags returns true if the string contains {{ }} Liquid expressions.
func ContainsLiquidTags(s string) bool {
	return strings.Contains(s, "{{")
}

// DefaultFromPath computes the default URL from a content file's relative path.
func DefaultFromPath(relPath string) string {
	// blog/my-post.md -> /blog/my-post/
	withoutExt := strings.TrimSuffix(relPath, filepath.Ext(relPath))
	withoutExt = filepath.ToSlash(withoutExt)

	// Handle index files
	if strings.HasSuffix(withoutExt, "/index") {
		withoutExt = strings.TrimSuffix(withoutExt, "/index")
	}
	if withoutExt == "index" {
		return "/"
	}

	return "/" + withoutExt + "/"
}

// ResolveFromCascade computes the output URL for a page using permalink
// patterns from the _data.yaml cascade. The lookup order is:
//  1. Front matter permalink (static or template)
//  2. Cascade "permalink" pattern from _data.yaml (supports both tokens and templates)
//  3. File path default (DefaultFromPath)
func ResolveFromCascade(page *content.Page, cascadeData map[string]interface{}, renderers ...PermalinkRenderer) (string, error) {
	if val, ok := page.FrontMatter["permalink"]; ok {
		if b, ok := val.(bool); ok && !b {
			return "", nil
		}
		if s, ok := val.(string); ok && s != "" {
			if ContainsLiquidTags(s) {
				return renderTemplatePermalink(s, page, renderers)
			}
			return s, nil
		}
	}

	if isIndexFile(page.RelPath) {
		return DefaultFromPath(page.RelPath), nil
	}

	if pattern, ok := cascadeData["permalink"].(string); ok && pattern != "" {
		if ContainsLiquidTags(pattern) {
			return renderTemplatePermalink(pattern, page, renderers)
		}
		return ResolveTokens(pattern, page), nil
	}

	return DefaultFromPath(page.RelPath), nil
}

// ResolveAliases returns all alias output paths for a page, as specified
// in the page's front matter "aliases" list. These are additional output
// locations for the same rendered content — not redirects.
func ResolveAliases(page *content.Page) ([]string, error) {
	if len(page.Aliases) == 0 {
		return nil, nil
	}
	return page.Aliases, nil
}

// renderTemplatePermalink renders a template permalink string through
// the provided renderer. Returns an error if no renderer is provided,
// the renderer fails, or the result is empty/whitespace.
func renderTemplatePermalink(source string, page *content.Page, renderers []PermalinkRenderer) (string, error) {
	if len(renderers) == 0 || renderers[0] == nil {
		return "", fmt.Errorf("template permalink %q requires a renderer but none was provided", source)
	}

	ctx := buildPermalinkContext(page)
	result, err := renderers[0](source, ctx)
	if err != nil {
		return "", fmt.Errorf("template permalink rendering: %w", err)
	}

	if strings.TrimSpace(result) == "" {
		return "", fmt.Errorf("template permalink %q rendered to empty string for %s", source, page.RelPath)
	}

	return result, nil
}

// buildPermalinkContext builds the template context map for permalink rendering.
// Includes all front matter fields, page date, slug, summary, and collection.
// Actively excludes url to prevent circular references.
func buildPermalinkContext(page *content.Page) map[string]interface{} {
	pageCtx := make(map[string]interface{}, len(page.FrontMatter)+4)
	for k, v := range page.FrontMatter {
		pageCtx[k] = v
	}
	if !page.Date.IsZero() {
		pageCtx["date"] = page.Date
	}
	// page.slug is the :slug token's value, with or without a front
	// matter slug (issue #1569).
	pageCtx["slug"] = ResolveSlug(page)
	if page.Summary != "" {
		pageCtx["summary"] = page.Summary
	}
	if page.Section != "" {
		pageCtx["collection"] = page.Section
	}
	delete(pageCtx, "url")
	delete(pageCtx, "permalink")

	return map[string]interface{}{
		"page": pageCtx,
	}
}

// ResolveSlug determines the slug for a page, the value of the :slug token
// and of page.slug (issue #1569). Priority:
// 1. Front matter slug field
// 2. Slugified title from front matter
// 3. Filename without extension
func ResolveSlug(page *content.Page) string {
	// Front matter slug override
	if page.Slug != "" {
		return page.Slug
	}
	if s := content.SlugText(page.FrontMatter["slug"]); s != "" {
		return s
	}

	// Slugified title
	if title, ok := page.FrontMatter["title"].(string); ok && title != "" {
		return slugify(title)
	}

	// Filename without extension
	return filenameWithoutExt(page.RelPath)
}

// isIndexFile returns true if the relative path refers to an index file
// (e.g., index.md, index.html, blog/index.md).
func isIndexFile(relPath string) bool {
	base := filepath.Base(relPath)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	return name == "index"
}

// filenameWithoutExt returns the base filename without its extension.
func filenameWithoutExt(relPath string) string {
	base := filepath.Base(relPath)
	ext := filepath.Ext(base)
	return strings.TrimSuffix(base, ext)
}

// nonAlphaNum matches any character that is not alphanumeric or a hyphen.
var nonAlphaNum = regexp.MustCompile(`[^a-z0-9-]+`)
var multiHyphen = regexp.MustCompile(`-{2,}`)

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
	s = multiHyphen.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	return s
}
