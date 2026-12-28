package pipeline

import (
	"fmt"
	"maps"
	"slices"

	"github.com/zeroedin/alloy/internal/collection"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/permalink"
)

// This file keeps every URL inside the output directory (issue #1773). A URL
// says where a file is written, so one that leaves the directory stops the
// build before anything is written.

// sitePath returns the clean form of url, a permalink's result, with a slash at
// its start. It returns an error when url isn't a path on this site or leaves
// the output directory.
func sitePath(url string) (string, error) {
	if err := permalink.CheckPath(url); err != nil {
		return url, err
	}
	url, err := permalink.Clean(url)
	if err != nil {
		return url, fmt.Errorf("permalink %w", err)
	}
	return permalink.FromRoot(url), nil
}

// cleanURLs cleans the URL and the aliases of page, and returns an error for
// one that leaves the output directory.
func cleanURLs(page *content.Page) error {
	url, err := permalink.Clean(page.URL)
	if err != nil {
		return pageError(page, fmt.Errorf("%s: URL %w", pageName(page), err))
	}
	page.URL = permalink.FromRoot(url)
	if len(page.Aliases) == 0 {
		return nil
	}
	aliases := make([]string, len(page.Aliases)) // pages can share a list
	for i, alias := range page.Aliases {
		if aliases[i], err = permalink.Clean(alias); err != nil {
			return frontMatterError(page, fmt.Errorf("%s: alias %w", pageName(page), err))
		}
	}
	page.Aliases = aliases
	return nil
}

// pageName returns the path of page for an error, with the plugin that added
// it, if one did: such a page has no file.
func pageName(page *content.Page) string {
	if page.Origin == "" {
		return page.RelPath
	}
	return page.RelPath + " (added by " + page.Origin + ")"
}

// checkTaxonomyURLs returns an error for a taxonomy whose name or permalink
// takes one of its pages outside the output directory.
func checkTaxonomyURLs(cfg *config.Config, taxonomies map[string]*collection.TaxonomyCollection) error {
	for _, name := range slices.Sorted(maps.Keys(taxonomies)) {
		taxCfg := cfg.Taxonomies[name]
		if taxCfg == nil {
			continue
		}
		for _, page := range collection.GenerateTaxonomyPages(taxonomies[name], taxCfg) {
			if _, err := permalink.Clean(page.URL); err != nil {
				return fmt.Errorf("taxonomy %q: URL %w", name, err)
			}
		}
	}
	return nil
}
