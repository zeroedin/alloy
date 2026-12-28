package pipeline

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/i18n"
	"github.com/zeroedin/alloy/internal/permalink"
)

// siteLanguages returns the languages the site is built by, lowest weight
// first, each from its own folder in contentDir. It returns nil when the site
// is built as one without languages, from contentDir itself: it has none in
// its config, or only a root language with no folder there (issue #1624).
func siteLanguages(cfg *config.Config, contentDir string) ([]i18n.LanguageContext, error) {
	if len(cfg.Languages) == 0 {
		return nil, nil
	}
	langs, err := i18n.BuildLanguageContexts(cfg.Languages)
	if err != nil {
		return nil, fmt.Errorf("i18n setup: %w", err)
	}
	for _, lc := range langs {
		if _, err := permalink.Clean("/" + i18n.OutputPrefix(lc.Code, lc.Root)); err != nil {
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

// languageCodes returns the codes of langs, and nil for none.
func languageCodes(langs []i18n.LanguageContext) []string {
	var codes []string
	for _, lc := range langs {
		codes = append(codes, lc.Code)
	}
	return codes
}
