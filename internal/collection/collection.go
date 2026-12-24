package collection

import (
	"fmt"
	"math"
	"math/big"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/sitetime"
)

// Collection represents a group of related pages (e.g., blog posts).
type Collection struct {
	Name   string
	Pages  []*content.Page
	frozen bool
}

// BuildCollections creates section collections from pages. A section becomes a
// collection if its permalink pattern contains date tokens (:year, :month, :day)
// OR it is listed in collectionNames. collectionNames may be nil.
// Draft pages are excluded.
func BuildCollections(pages []*content.Page, permalinkCfg map[string]string, collectionNames []string) map[string]*Collection {
	sections := collectableSections(permalinkCfg, collectionNames)

	collections := make(map[string]*Collection)
	for _, page := range pages {
		if page.Draft {
			continue
		}
		if !sections[page.Section] {
			continue
		}
		if isSectionIndex(page.RelPath, page.Section) {
			continue
		}
		c, ok := collections[page.Section]
		if !ok {
			c = &Collection{Name: page.Section}
			collections[page.Section] = c
		}
		c.Pages = append(c.Pages, page)
	}

	return collections
}

// collectableSections returns the set of section names that qualify as collections,
// combining date-token permalink discovery with explicit collectionNames config.
func collectableSections(permalinkCfg map[string]string, collectionNames []string) map[string]bool {
	sections := make(map[string]bool)
	for section, pattern := range permalinkCfg {
		// "default" is the fallback permalink pattern, not a real section name.
		// collectionNames does not need this guard — those are literal section names from config.
		if section == "default" {
			continue
		}
		if containsDateToken(pattern) {
			sections[section] = true
		}
	}
	for _, name := range collectionNames {
		sections[name] = true
	}
	return sections
}

// HasCollection reports whether a site has at least one collection: a section
// named in collectionNames, or one whose permalink pattern has a date token
// (issue #1320). It applies the same rule as collectableSections.
func HasCollection(permalinkCfg map[string]string, collectionNames []string) bool {
	return len(collectableSections(permalinkCfg, collectionNames)) > 0
}

// isSectionIndex returns true if the page is a section-level index file
// (e.g., blog/index.md) as opposed to a page bundle index file
// (e.g., blog/second-post/index.md). Section indexes are containers,
// not collection members. Page bundles ARE collection members.
func isSectionIndex(relPath string, section string) bool {
	base := filepath.Base(relPath)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	return name == "index" && filepath.Dir(relPath) == section
}

// containsDateToken checks if a pattern has :year, :month, or :day.
func containsDateToken(pattern string) bool {
	return strings.Contains(pattern, ":year") ||
		strings.Contains(pattern, ":month") ||
		strings.Contains(pattern, ":day")
}

// SortPages sorts a slice of pages by the given field and order.
func SortPages(pages []*content.Page, sortBy string, order string) []*content.Page {
	result := make([]*content.Page, len(pages))
	copy(result, pages)

	sort.SliceStable(result, func(i, j int) bool {
		a, b := result[i], result[j]

		switch sortBy {
		case "date":
			aHasDate := !a.Date.IsZero()
			bHasDate := !b.Date.IsZero()

			// Dateless pages always sort after dated pages
			if aHasDate && !bHasDate {
				return true
			}
			if !aHasDate && bHasDate {
				return false
			}
			if !aHasDate && !bHasDate {
				// Both dateless: sort by filename ascending
				return a.RelPath < b.RelPath
			}

			// Both have dates
			if !a.Date.Equal(b.Date) {
				if order == "asc" {
					return a.Date.Before(b.Date)
				}
				return a.Date.After(b.Date)
			}

			// Same date: filename ascending tiebreaker
			return a.RelPath < b.RelPath
		}

		return false
	})

	return result
}

// Sort sorts a collection's pages by its sortBy and order: "date" and
// "desc" when either is empty (issue #1418).
func Sort(pages []*content.Page, sortBy, order string) []*content.Page {
	if sortBy == "" {
		sortBy = "date"
	}
	if order == "" {
		order = "desc"
	}
	if sortBy == "date" {
		return SortPages(pages, "date", order)
	}
	return SortByKey(pages, sortBy, order)
}

// SortByKey sorts pages by a front matter key. Values compare as the sort
// filter compares them: numbers, and strings of digits only, as numbers,
// anything else as text, and numbers before text. Pages without the key go
// last in both orders, by
// path, and ties go by path, A to Z (issue #1418).
func SortByKey(pages []*content.Page, key, order string) []*content.Page {
	result := make([]*content.Page, len(pages))
	copy(result, pages)

	sort.SliceStable(result, func(i, j int) bool {
		a, b := result[i], result[j]
		av, bv := a.FrontMatter[key], b.FrontMatter[key]
		if (av != nil) != (bv != nil) {
			return av != nil
		}
		if av != nil {
			if cmp := compareKeyValues(av, bv); cmp != 0 {
				if order == "asc" {
					return cmp < 0
				}
				return cmp > 0
			}
		}
		return a.RelPath < b.RelPath
	})

	return result
}

// compareKeyValues compares two non-nil front matter values for SortByKey.
func compareKeyValues(a, b interface{}) int {
	aRank, aVal, aOk := numberValue(a)
	bRank, bVal, bOk := numberValue(b)
	if aOk && bOk {
		return compareNumbers(aRank, aVal, bRank, bVal)
	}
	// Numbers come before text, so the order is the same whatever the
	// pages' order (issue #1418).
	if aOk != bOk {
		if aOk {
			return -1
		}
		return 1
	}
	return strings.Compare(fmt.Sprintf("%v", a), fmt.Sprintf("%v", b))
}

// Ranks of a number for sorting: every finite value sits between -Inf and
// +Inf, and NaN, which has no value to compare, comes after every other
// number (issue #1443).
const (
	rankNegInf = iota
	rankFinite
	rankPosInf
	rankNaN
)

// numberValue reads an int, an int64, a uint64, a float32, a float64 or a
// string of digits only as a number: its rank and, for a finite number, its
// exact value. Comparing exact values, not float64s, gives one order for
// every mix of integers, floats and digit strings, however large (issue
// #1443).
func numberValue(v interface{}) (int, *big.Rat, bool) {
	switch n := v.(type) {
	case int:
		return rankFinite, new(big.Rat).SetInt64(int64(n)), true
	case int64:
		return rankFinite, new(big.Rat).SetInt64(n), true
	case uint64:
		// YAML reads an integer from 2^63 to 2^64 - 1 as a uint64.
		return rankFinite, new(big.Rat).SetUint64(n), true
	case float32:
		return floatValue(float64(n))
	case float64:
		return floatValue(n)
	case string:
		if n == "" {
			return 0, nil, false
		}
		for _, c := range n {
			if c < '0' || c > '9' {
				return 0, nil, false
			}
		}
		i, ok := new(big.Int).SetString(n, 10)
		if !ok {
			return 0, nil, false
		}
		return rankFinite, new(big.Rat).SetInt(i), true
	}
	return 0, nil, false
}

// floatValue ranks a float. big.Rat.SetFloat64 is exact for every finite
// float, and returns nil for an infinity or NaN, so those are ranked first.
func floatValue(f float64) (int, *big.Rat, bool) {
	switch {
	case math.IsNaN(f):
		return rankNaN, nil, true
	case math.IsInf(f, 1):
		return rankPosInf, nil, true
	case math.IsInf(f, -1):
		return rankNegInf, nil, true
	}
	return rankFinite, new(big.Rat).SetFloat64(f), true
}

// compareNumbers compares two numbers from numberValue: by rank, then by
// exact value when both are finite.
func compareNumbers(aRank int, aVal *big.Rat, bRank int, bVal *big.Rat) int {
	if aRank != bRank {
		if aRank < bRank {
			return -1
		}
		return 1
	}
	if aRank != rankFinite {
		return 0
	}
	return aVal.Cmp(bVal)
}

// SortByFrontMatter sorts pages by a front matter field value.
// Used for custom sort fields like "weight", "title", etc.
func SortByFrontMatter(pages []*content.Page, field string, order string) []*content.Page {
	result := make([]*content.Page, len(pages))
	copy(result, pages)

	sort.SliceStable(result, func(i, j int) bool {
		aVal := result[i].FrontMatter[field]
		bVal := result[j].FrontMatter[field]

		cmp := compareValues(aVal, bVal)
		if order == "desc" {
			return cmp > 0
		}
		return cmp < 0
	})

	return result
}

// compareValues compares two interface values for sorting.
func compareValues(a, b interface{}) int {
	// Handle nil
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return 1
	}
	if b == nil {
		return -1
	}

	// Try numeric comparison
	aNum, aOk := toFloat64(a)
	bNum, bOk := toFloat64(b)
	if aOk && bOk {
		if aNum < bNum {
			return -1
		}
		if aNum > bNum {
			return 1
		}
		return 0
	}

	// Fall back to string comparison
	aStr := fmt.Sprintf("%v", a)
	bStr := fmt.Sprintf("%v", b)
	if aStr < bStr {
		return -1
	}
	if aStr > bStr {
		return 1
	}
	return 0
}

func toFloat64(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case float32:
		return float64(n), true
	}
	return 0, false
}

// Freeze marks a collection as read-only. After freezing, any attempt
// to modify Pages should return an error.
func (c *Collection) Freeze() {
	c.frozen = true
}

// IsFrozen returns whether the collection has been frozen.
func (c *Collection) IsFrozen() bool {
	return c.frozen
}

// AddPage appends a page to the collection. Returns error if frozen.
func (c *Collection) AddPage(page *content.Page) error {
	if c.frozen {
		return fmt.Errorf("cannot add page to frozen collection %q", c.Name)
	}
	c.Pages = append(c.Pages, page)
	return nil
}

// BuildCollectionsWithMode builds collections with lifecycle filtering based on mode.
// devMode=true includes drafts; devMode=false excludes them.
// collectionNames lists sections that are explicitly declared as collections.
func BuildCollectionsWithMode(pages []*content.Page, permalinkCfg map[string]string, collectionNames []string, devMode bool) map[string]*Collection {
	filtered := content.FilterByLifecycle(pages, sitetime.Now(), devMode)
	return buildCollectionsIncludeAll(filtered, permalinkCfg, collectionNames)
}

// buildCollectionsIncludeAll creates section collections from pre-filtered pages.
// Unlike BuildCollections, this does not re-filter drafts since lifecycle filtering
// has already been applied.
func buildCollectionsIncludeAll(pages []*content.Page, permalinkCfg map[string]string, collectionNames []string) map[string]*Collection {
	sections := collectableSections(permalinkCfg, collectionNames)

	collections := make(map[string]*Collection)
	for _, page := range pages {
		if !sections[page.Section] {
			continue
		}
		if isSectionIndex(page.RelPath, page.Section) {
			continue
		}
		c, ok := collections[page.Section]
		if !ok {
			c = &Collection{Name: page.Section}
			collections[page.Section] = c
		}
		c.Pages = append(c.Pages, page)
	}

	return collections
}
