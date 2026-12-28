package pipeline

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/zeroedin/alloy/internal/collection"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/fetch"
	"github.com/zeroedin/alloy/internal/i18n"
	"github.com/zeroedin/alloy/internal/output"
	"github.com/zeroedin/alloy/internal/permalink"
	tmpl "github.com/zeroedin/alloy/internal/template"
	"github.com/zeroedin/alloy/internal/validation"
)

// pageManifestVersion is the version of .alloy/page-manifest.json's format.
// A change that could break a reader raises it (issue #1557).
const pageManifestVersion = 1

// manifestPage is one page in .alloy/page-manifest.json.
type manifestPage struct {
	URL     string   `json:"url"`
	Source  string   `json:"source"`
	Aliases []string `json:"aliases,omitempty"`
	Outputs []string `json:"outputs,omitempty"`
	Lang    string   `json:"lang,omitempty"`
	// LinkedFrom holds the URLs of the pages that link to this one
	// (issue #1561).
	LinkedFrom []string `json:"linkedFrom,omitempty"`
}

type pageManifest struct {
	Version int            `json:"version"`
	Pages   []manifestPage `json:"pages"`
}

// manifestPages lists each page a build writes, with the file to edit to
// change it: its content file, or its Origin for a page a plugin added.
// Taxonomy pages are left out: taxonomyManifestPages lists them. langCodes
// is nil on a single-language site.
func manifestPages(cfg *config.Config, pages []*content.Page, langCodes []string, layoutsDir string, permalinkCfg map[string]string) []manifestPage {
	contentDir := resolveDir(cfg.ProjectRoot, cfg.Structure.Content)
	contentLabel := validation.SourceDirLabel(cfg.ProjectRoot, contentDir)

	var result []manifestPage
	for _, page := range pages {
		if page.Kind == "taxonomy" || page.Kind == "taxonomy_term" {
			continue
		}
		if !output.ShouldWrite(page.URL) {
			continue
		}
		source := page.Origin
		if source == "" {
			source = filepath.ToSlash(page.RelPath)
			if contentLabel != "" {
				source = contentLabel + "/" + source
			}
		}
		mp := manifestPage{URL: page.URL, Source: source}
		if aliases, _ := permalink.ResolveAliases(page); len(aliases) > 0 {
			mp.Aliases = append([]string(nil), aliases...)
		}
		if formats, written := otherFormats(page, layoutsDir, permalinkCfg); written {
			for _, path := range formats {
				mp.Outputs = append(mp.Outputs, "/"+filepath.ToSlash(path))
			}
		}
		if langCodes != nil {
			mp.Lang = pageLang(page, langCodes)
		}
		result = append(result, mp)
	}
	return result
}

// pageLang returns the language a page is built with on a multilingual site.
// A content page's is its lang when that's one of the site's languages: Build
// sets it from the page's folder, and a hook can change it. A rebuild doesn't
// set it, so any other lang there, such as fr-FR, gives way to the folder's.
// A page a plugin added has only its lang front matter: its path isn't a
// file's, so a folder in it gives no language.
func pageLang(page *content.Page, langCodes []string) string {
	lang, _ := page.FrontMatter["lang"].(string)
	if page.Origin != "" || slices.Contains(langCodes, lang) {
		return lang
	}
	folder, _, _ := strings.Cut(filepath.ToSlash(page.RelPath), "/")
	if slices.Contains(langCodes, folder) {
		return folder
	}
	return lang
}

// taxonomyManifestPages lists the pages one language's taxonomies make, as
// generateTaxonomyPages makes them, each with the layout that renders it as
// its source. langCtx is nil on a single-language site.
func taxonomyManifestPages(cfg *config.Config, taxonomies map[string]*collection.TaxonomyCollection, langCtx *i18n.LanguageContext, layoutsDir string) []manifestPage {
	var urlPrefix, lang string
	if langCtx != nil {
		urlPrefix = i18n.OutputPrefix(langCtx.Code, langCtx.Root)
		lang = langCtx.Code
	}
	var result []manifestPage
	for taxName, tc := range taxonomies {
		taxCfg := cfg.Taxonomies[taxName]
		if taxCfg == nil || !taxCfg.ShouldRender() {
			continue
		}
		layoutPath, err := tmpl.ResolveTaxonomyLayout(taxName, taxCfg.Layout, layoutsDir)
		if err != nil {
			continue
		}
		source := layoutPath
		if rel, relErr := filepath.Rel(cfg.ProjectRoot, layoutPath); relErr == nil {
			source = rel
		}
		source = filepath.ToSlash(source)
		for _, tp := range collection.GenerateTaxonomyPages(tc, taxCfg) {
			url := tp.URL
			if lang != "" {
				url = "/" + urlPrefix + strings.TrimPrefix(url, "/")
			}
			result = append(result, manifestPage{URL: url, Source: source, Lang: lang})
		}
	}
	return result
}

// writtenPages returns the pages whose output is in outputs. A rebuild knows of
// a new term as soon as a page has it, but doesn't always write the term's
// page, such as after a _data.yaml edit.
func writtenPages(pages []manifestPage, outputs []string) []manifestPage {
	written := make(map[string]bool, len(outputs))
	for _, path := range outputs {
		written[path] = true
	}
	var result []manifestPage
	for _, p := range pages {
		if written[output.ComputeOutputPath(p.URL)] {
			result = append(result, p)
		}
	}
	return result
}

// encodePageManifest encodes the pages sorted by URL, so the same site
// always gives the same file.
func encodePageManifest(pages []manifestPage) ([]byte, error) {
	sorted := append([]manifestPage{}, pages...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].URL != sorted[j].URL {
			return sorted[i].URL < sorted[j].URL
		}
		return sorted[i].Source < sorted[j].Source
	})
	b, err := json.MarshalIndent(pageManifest{Version: pageManifestVersion, Pages: sorted}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// writePageManifest writes .alloy/page-manifest.json (issue #1557). It
// writes a temporary file in .alloy/ and renames it over the manifest, so a
// reader never sees half a file. An unchanged manifest isn't written again.
//
// Every successful build writes it, one with no pages too, so a site whose
// last page is deleted doesn't keep listing it. A failure is only a warning:
// the site itself is built.
func writePageManifest(cfg *config.Config, pages []manifestPage) {
	if err := replacePageManifest(cfg.ProjectRoot, hideInManifest(cfg, pages)); err != nil {
		log.Printf("warning: writing .alloy/page-manifest.json: %v", err)
	}
}

// hideInManifest returns pages with ${NAME} in place of the value of a variable
// that a source sends in its headers. alloy dev writes the manifest before
// CheckOutput finds the value in the site (issue #1777).
func hideInManifest(cfg *config.Config, pages []manifestPage) []manifestPage {
	variables := headerVariables(cfg)
	if len(variables) == 0 {
		return pages
	}
	hide := func(text string) string { return fetch.RedactText(text, variables) }
	hideAll := func(texts []string) []string {
		var hidden []string
		for _, text := range texts {
			hidden = append(hidden, hide(text))
		}
		return hidden
	}
	hidden := slices.Clone(pages)
	for i := range hidden {
		p := &hidden[i]
		p.URL, p.Source = hide(p.URL), hide(p.Source)
		p.Aliases, p.Outputs, p.LinkedFrom = hideAll(p.Aliases), hideAll(p.Outputs), hideAll(p.LinkedFrom)
	}
	return hidden
}

func replacePageManifest(projectRoot string, pages []manifestPage) error {
	b, err := encodePageManifest(pages)
	if err != nil {
		return err
	}
	dir := filepath.Join(projectRoot, ".alloy")
	path := filepath.Join(dir, "page-manifest.json")
	if old, readErr := os.ReadFile(path); readErr == nil && bytes.Equal(old, b) {
		return nil
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "page-manifest-*.json")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, 0644); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("renaming %s: %w", filepath.Base(tmpPath), err)
	}
	return nil
}
