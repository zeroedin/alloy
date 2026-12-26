package fileutil

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

func normalizeExcludePattern(pattern string) string {
	p := filepath.ToSlash(pattern)
	if !strings.Contains(p, "/") {
		return "**/" + p
	}
	if strings.HasSuffix(p, "/") {
		return p + "**"
	}
	return p
}

// NormalizeExcludePatterns pre-normalizes exclude patterns for repeated matching.
func NormalizeExcludePatterns(patterns []string) []string {
	normalized := make([]string, len(patterns))
	for i, p := range patterns {
		normalized[i] = normalizeExcludePattern(p)
	}
	return normalized
}

// MatchExclude reports whether relPath matches any of the exclude patterns.
func MatchExclude(patterns []string, relPath string) (bool, error) {
	return MatchExcludeNormalized(NormalizeExcludePatterns(patterns), relPath)
}

// MatchExcludeNormalized is MatchExclude for patterns from
// NormalizeExcludePatterns.
func MatchExcludeNormalized(normalized []string, relPath string) (bool, error) {
	slashed := filepath.ToSlash(relPath)
	for _, norm := range normalized {
		matched, err := doublestar.Match(norm, slashed)
		if err != nil {
			return false, fmt.Errorf("exclude pattern %q: %w", norm, err)
		}
		if matched {
			return true, nil
		}
	}
	return false, nil
}
