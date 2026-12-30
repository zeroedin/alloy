package pipeline

import "github.com/zeroedin/alloy/internal/i18n"

// languageCodes returns the codes of langs, and nil for none.
func languageCodes(langs []i18n.LanguageContext) []string {
	var codes []string
	for _, lc := range langs {
		codes = append(codes, lc.Code)
	}
	return codes
}
