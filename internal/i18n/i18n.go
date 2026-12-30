package i18n

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/permalink"
)

// LanguageContext holds the active language state during a build.
type LanguageContext struct {
	Code    string
	Title   string
	Strings map[string]string
	Root    bool
}

// BuildLanguageContexts creates a LanguageContext for each declared language.
// Returns contexts sorted by weight (lowest first = default language), then
// by code.
func BuildLanguageContexts(cfg map[string]*config.LanguageConfig) ([]LanguageContext, error) {
	if cfg == nil || len(cfg) == 0 {
		return nil, fmt.Errorf("no languages configured: at least one language must be declared")
	}

	contexts := make([]LanguageContext, 0, len(cfg))
	for code, langCfg := range cfg {
		// "fr:" with nothing after it: every setting is optional (issue #1656).
		if langCfg == nil {
			langCfg = &config.LanguageConfig{}
		}
		contexts = append(contexts, LanguageContext{
			Code:    code,
			Title:   langCfg.Title,
			Strings: langCfg.Strings,
			Root:    langCfg.Root,
		})
	}

	// Sort by weight (lowest first), then by code: cfg has no order of its own
	// (issue #1671).
	sort.Slice(contexts, func(i, j int) bool {
		wi := 0
		wj := 0
		if c := cfg[contexts[i].Code]; c != nil {
			wi = c.Weight
		}
		if c := cfg[contexts[j].Code]; c != nil {
			wj = c.Weight
		}
		if wi != wj {
			return wi < wj
		}
		return contexts[i].Code < contexts[j].Code
	})

	return contexts, nil
}

// SiteLanguages returns the languages the site is built by, lowest weight
// first, each from its own folder in contentDir. It returns nil when the site
// is built as one without languages, from contentDir itself: it has none in
// its config, or only a root language with no folder there (issue #1624).
func SiteLanguages(cfg *config.Config, contentDir string) ([]LanguageContext, error) {
	if len(cfg.Languages) == 0 {
		return nil, nil
	}
	langs, err := BuildLanguageContexts(cfg.Languages)
	if err != nil {
		return nil, fmt.Errorf("i18n setup: %w", err)
	}
	for _, lc := range langs {
		if _, err := permalink.Clean("/" + OutputPrefix(lc.Code, lc.Root)); err != nil {
			return nil, fmt.Errorf("language %q: URL %w", lc.Code, err)
		}
	}
	if len(langs) == 1 && langs[0].Root {
		info, statErr := os.Stat(filepath.Join(contentDir, langs[0].Code))
		if statErr != nil || !info.IsDir() {
			return nil, nil
		}
	}
	return langs, nil
}

// LinkTranslations connects pages across languages by matching relative paths.
// It strips any leading language prefix (matching entries in `languages`) from
// RelPath before grouping, so "en/about.md" and "fr/about.md" are linked.
// The pages that pagination makes share their source's path, so they're
// matched by page number too: page 2 with page 2 (issue #1657).
func LinkTranslations(pages []*content.Page, languages []string) error {
	langSet := make(map[string]bool, len(languages))
	for _, l := range languages {
		langSet[l] = true
	}

	// Group pages by RelPath with language prefix stripped, and page number.
	// A page without pagination counts as page 1.
	type pageKey struct {
		path   string
		number int
	}
	groups := make(map[pageKey][]*content.Page)
	for _, page := range pages {
		key := pageKey{TranslationPath(page.RelPath, langSet), max(page.PageNumber, 1)}
		groups[key] = append(groups[key], page)
	}

	// For each group with multiple pages, link them as translations
	for _, group := range groups {
		if len(group) < 2 {
			continue
		}
		for i, page := range group {
			for j, other := range group {
				if i != j {
					page.Translations = append(page.Translations, other)
				}
			}
		}
	}

	return nil
}

// OutputPrefix returns the output directory prefix for a language.
// Root languages output at "/" (empty prefix); non-root get "lang/" prefix,
// clean unless it leaves the output directory, which stops the build (issue
// #1773).
func OutputPrefix(langCode string, isRoot bool) string {
	if isRoot {
		return ""
	}
	prefix, _ := permalink.Clean("/" + langCode + "/")
	return strings.TrimPrefix(prefix, "/")
}

// ContentTreeRoute determines the content directory path for a language.
// Returns "content/<lang>/" for language-specific content trees.
func ContentTreeRoute(langCode string) string {
	return "content/" + langCode + "/"
}

// LanguageData returns the site.language data cascade entry for a language context.
func LanguageData(ctx LanguageContext) map[string]interface{} {
	data := map[string]interface{}{
		"code":  ctx.Code,
		"title": ctx.Title,
		"root":  ctx.Root,
	}
	if ctx.Strings != nil {
		data["strings"] = ctx.Strings
	}
	return data
}

// TranslationPath returns relPath without the language in front, if it's one of
// langSet: "fr/about.md" → "about.md". A page and its translations share it.
func TranslationPath(relPath string, langSet map[string]bool) string {
	normalized := filepath.ToSlash(relPath)
	parts := strings.SplitN(normalized, "/", 2)
	if len(parts) == 2 && langSet[parts[0]] {
		return parts[1]
	}
	return relPath
}

// FilterByLanguage filters a page slice to only include pages for a given language.
func FilterByLanguage(pages []*content.Page, langCode string) []*content.Page {
	var result []*content.Page
	for _, page := range pages {
		if lang, ok := page.FrontMatter["lang"].(string); ok && lang == langCode {
			result = append(result, page)
		}
	}
	return result
}

// BuildTaxonomiesForLanguage generates taxonomy pages scoped to a specific language.
func BuildTaxonomiesForLanguage(langCode string, pages []*content.Page) map[string]interface{} {
	taxonomies := make(map[string]interface{})

	for _, page := range pages {
		fm := page.FrontMatter
		// Check common taxonomy fields (tags, categories)
		for _, field := range []string{"tags", "categories"} {
			if vals, ok := fm[field]; ok {
				if items, ok := vals.([]interface{}); ok {
					termMap, exists := taxonomies[field]
					if !exists {
						termMap = make(map[string][]*content.Page)
						taxonomies[field] = termMap
					}
					tm := termMap.(map[string][]*content.Page)
					for _, item := range items {
						if term, ok := item.(string); ok {
							tm[term] = append(tm[term], page)
						}
					}
				}
			}
		}
	}

	return taxonomies
}

// LanguageSiteTitle returns the site title for a specific language,
// using the language-specific override if available, falling back to global title.
func LanguageSiteTitle(globalTitle string, langCfg *config.LanguageConfig) string {
	if langCfg != nil && langCfg.Title != "" {
		return langCfg.Title
	}
	return globalTitle
}

// TranslationInfo holds URL and language code for a page translation.
type TranslationInfo struct {
	URL      string
	LangCode string
}

// GetTranslations returns translation info for a page's linked translations.
func GetTranslations(page *content.Page) []TranslationInfo {
	var translations []TranslationInfo
	for _, t := range page.Translations {
		langCode := ""
		if lang, ok := t.FrontMatter["lang"].(string); ok {
			langCode = lang
		} else {
			// Extract language code from path (e.g., "fr/about.md" → "fr")
			parts := strings.SplitN(filepath.ToSlash(t.RelPath), "/", 2)
			if len(parts) > 1 {
				langCode = parts[0]
			}
		}
		translations = append(translations, TranslationInfo{
			URL:      t.URL,
			LangCode: langCode,
		})
	}
	return translations
}
