package pipeline

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"unique"

	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/cache"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/fetch"
	"github.com/zeroedin/alloy/internal/links"
	"github.com/zeroedin/alloy/internal/output"
	"github.com/zeroedin/alloy/internal/permalink"
	"github.com/zeroedin/alloy/internal/validation"
)

// This file checks the links in the finished pages (issue #1561). A build
// reads them just before it writes the pages, and checks them once it knows
// every output path. alloy dev keeps them in the build cache, since a deleted
// page breaks links on pages that a rebuild doesn't render again.

// pageLinks holds the links of each HTML page, and those of its aliases.
type pageLinks map[linksKey][]unique.Handle[links.Link]

// linksKey is the output path of a page or an alias. In alloy dev they can have
// the same one, until the site's author solves that conflict.
type linksKey struct {
	path  string
	alias bool
}

// readLinks reads the links in the pages about to be written. An alias has the
// same HTML as its page, but a relative link in it can lead somewhere else. So
// an alias gets only the links with another target than from the page, and the
// rest count once, for the page (issue #1728).
func readLinks(cfg *config.Config, pages []*content.Page) pageLinks {
	site := links.NewSite(cfg.BaseURL)
	found := make(pageLinks, len(pages))
	var mu sync.Mutex
	var wg sync.WaitGroup
	queue := make(chan *content.Page)
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for page := range queue {
				path := output.ComputeOutputPath(page.URL)
				in := site.In(page.RenderedBody, path)
				byPath := pageLinks{{path: path}: in}
				aliases, _ := permalink.ResolveAliases(page)
				onPage := make(map[unique.Handle[links.Link]]bool)
				if len(aliases) > 0 {
					for _, h := range in {
						onPage[h] = true
					}
				}
				for _, alias := range aliases {
					path := output.ComputeOutputPath(alias)
					if filepath.Ext(path) != ".html" {
						continue
					}
					byPath[linksKey{path, true}] = slices.DeleteFunc(site.In(page.RenderedBody, path), func(h unique.Handle[links.Link]) bool {
						return onPage[h]
					})
				}
				mu.Lock()
				maps.Copy(found, byPath)
				mu.Unlock()
			}
		})
	}
	for _, page := range pages {
		if output.ShouldWrite(page.URL) && filepath.Ext(output.ComputeOutputPath(page.URL)) == ".html" {
			queue <- page
		}
	}
	close(queue)
	wg.Wait()
	return found
}

// linkedPages lists the site's pages, by URL, with the links read for them, and
// the aliases with links of their own. A page this build didn't render keeps
// those of its last render, in previous.
func linkedPages(manifest []manifestPage, read pageLinks, previous []links.Page) []links.Page {
	kept := make(pageLinks, len(previous))
	for _, p := range previous {
		kept[linksKey{output.ComputeOutputPath(p.URL), p.Alias}] = p.Links
	}
	linksOf := func(url string, alias bool) []unique.Handle[links.Link] {
		key := linksKey{output.ComputeOutputPath(url), alias}
		if in, ok := read[key]; ok {
			return in
		}
		return kept[key]
	}
	pages := make([]links.Page, 0, len(manifest))
	for _, p := range manifest {
		pages = append(pages, links.Page{URL: p.URL, Source: p.Source, Links: linksOf(p.URL, false)})
		for _, alias := range p.Aliases {
			if in := linksOf(alias, true); len(in) > 0 {
				pages = append(pages, links.Page{URL: alias, Source: p.Source, Links: in, Alias: true})
			}
		}
	}
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].URL < pages[j].URL })
	return pages
}

// linkOutput returns the output file that a link to target opens: the file
// itself or the index.html in the folder. A slash at the end is only for a
// folder: servers give 404 for /logo.svg/ (issue #1719).
func linkOutput(target string, outputs map[string]bool) (string, bool) {
	path := strings.Trim(target, "/")
	if !strings.HasSuffix(target, "/") && outputs[path] {
		return path, true
	}
	path = strings.TrimPrefix(path+"/index.html", "/")
	return path, outputs[path]
}

// CheckLinks returns the links that go nowhere in the pages c has from the
// last build: those to a path that isn't in claims, every output path of the
// site, nor in links.ignore. A page also claims formats that aren't written.
func CheckLinks(cfg *config.Config, c *cache.Cache, claims []validation.OutputPathEntry) []builderr.Warning {
	if c == nil {
		return nil
	}
	pages, drafts, unwritten := c.Links()
	outputs := make(map[string]bool, len(claims))
	for _, claim := range claims {
		if path := strings.TrimPrefix(filepath.ToSlash(claim.Path), "/"); !unwritten[path] {
			outputs[path] = true
		}
	}
	ignored := func(target string) bool {
		for _, prefix := range cfg.Links.Ignore {
			if strings.HasPrefix(target, prefix) || target+"/" == prefix {
				return true
			}
		}
		return false
	}

	var broken []builderr.Warning
	var bases []string // the <base> that each broken link starts from
	fine := make(map[unique.Handle[links.Link]]bool)
	for _, page := range pages {
		for _, h := range page.Links {
			if fine[h] {
				continue
			}
			link := h.Value()
			if _, ok := linkOutput(link.Target, outputs); ok || ignored(link.Target) {
				fine[h] = true
				continue
			}
			_, draft := linkOutput(link.Target, drafts)
			broken = append(broken, builderr.Warning{
				Stage:  builderr.StageLinks,
				Page:   page.Source,
				URL:    page.URL,
				Link:   link.Written,
				Target: link.Target,
				Draft:  draft,
			})
			bases = append(bases, link.Base)
		}
	}
	hideHeaderValues(cfg, broken, bases)
	return broken
}

// hideHeaderValues puts ${NAME} in the broken links in place of the value of a
// variable that a source sends in its headers. alloy dev lists them before
// CheckOutput finds the value in the page (issue #1757). bases has the <base>
// that each link starts from, or "".
func hideHeaderValues(cfg *config.Config, broken []builderr.Warning, bases []string) {
	variables := headerVariables(cfg)
	if len(broken) == 0 || len(variables) == 0 {
		return
	}
	hide := func(text string) string { return fetch.RedactText(text, variables) }
	// A target is decoded, ends at a ?, and loses a folder to each .., so it
	// can have such a value in a form that hide doesn't know, or a part of it.
	changes := slices.ContainsFunc(variables, func(v fetch.Variable) bool {
		return strings.ContainsAny(v.Value, "/?#% \t")
	})
	for i := range broken {
		b := &broken[i]
		url, link, target := hide(b.URL), hide(b.Link), hide(b.Target)
		if changes {
			// The link's own path, when a value is in it or in what it starts
			// from: the page's URL or its <base>.
			own := link
			if end := strings.IndexAny(own, "?#"); end >= 0 {
				own = own[:end]
			}
			if url != b.URL || hide(bases[i]) != bases[i] || !strings.HasPrefix(b.Link, own) {
				target = own
			}
		}
		b.Page, b.URL, b.Link, b.Target = hide(b.Page), url, link, target
	}
}

// addLinkedFrom gives each page in the manifest the URLs of the other pages
// that link to it, or to one of its aliases or other formats. An alias isn't
// listed as one that links to it.
func addLinkedFrom(manifest []manifestPage, pages []links.Page) {
	outputs := make(map[string]bool)
	owner := make(map[string]int) // output path → index in manifest
	own := func(path string, i int) {
		outputs[path] = true
		owner[path] = i
	}
	for i, p := range manifest {
		own(output.ComputeOutputPath(p.URL), i)
		for _, alias := range p.Aliases {
			own(output.ComputeOutputPath(alias), i)
		}
		for _, path := range p.Outputs {
			own(strings.TrimPrefix(path, "/"), i)
		}
	}

	targets := make(map[unique.Handle[links.Link]]int) // -1: not a page
	for _, page := range pages {                       // by URL, so each list is sorted
		if page.Alias {
			continue
		}
		for _, h := range page.Links {
			i, ok := targets[h]
			if !ok {
				i = -1
				if path, found := linkOutput(h.Value().Target, outputs); found {
					i = owner[path]
				}
				targets[h] = i
			}
			if i < 0 {
				continue
			}
			p := &manifest[i]
			if n := len(p.LinkedFrom); p.URL != page.URL && (n == 0 || p.LinkedFrom[n-1] != page.URL) {
				p.LinkedFrom = append(p.LinkedFrom, page.URL)
			}
		}
	}
}

// draftOutputs returns the output paths the drafts among pages have in alloy
// dev, for a warning to say that a link's target is one. resolve returns a
// page's URL. A draft that doesn't resolve is left out: it isn't built, so it
// can't fail the build. The drafts may get their folder's data, so the build
// must be done with them.
func draftOutputs(pages []*content.Page, ps *PipelineState, layoutsDir string, permalinkCfg map[string]string, resolve func(*content.Page) (string, error)) map[string]bool {
	outputs := make(map[string]bool)
	for _, page := range pages {
		if !page.Draft {
			continue
		}
		url, err := resolve(page)
		if err != nil {
			continue
		}
		if output.ShouldWrite(url) {
			outputs[output.ComputeOutputPath(url)] = true
		} else if applyFolderData(page, ps); itemPermalink(page.FrontMatter) == "" {
			continue
		}
		// The first page that pagination makes has the aliases, also when the
		// source page has no URL (issue #1675).
		aliases, _ := permalink.ResolveAliases(page)
		for _, alias := range aliases {
			if alias, err := permalink.Clean(alias); err == nil {
				outputs[output.ComputeOutputPath(alias)] = true
			}
		}
		if url != "" && pageHasNonHTMLOutput(page) {
			page.URL = url
			applyFolderData(page, ps) // it can set the layout
			if formats, written := otherFormats(page, layoutsDir, permalinkCfg); written {
				for _, path := range formats {
					outputs[path] = true
				}
			}
		}
	}
	return outputs
}

// unwrittenFormats returns the output paths that pages claim for formats the
// build doesn't write. Every other claim is of a file that's there.
func unwrittenFormats(pages []*content.Page, layoutsDir string, permalinkCfg map[string]string) map[string]bool {
	unwritten := make(map[string]bool)
	for _, page := range pages {
		if page.Kind == "taxonomy" || page.Kind == "taxonomy_term" || !output.ShouldWrite(page.URL) {
			continue
		}
		if formats, written := otherFormats(page, layoutsDir, permalinkCfg); !written {
			for _, path := range formats {
				unwritten[path] = true
			}
		}
	}
	return unwritten
}

// FailOnBrokenLinks returns the error that broken links are with
// links.failOnBroken, or nil. alloy dev goes on, so a page can link to one
// that isn't written yet.
func FailOnBrokenLinks(cfg *config.Config, broken []builderr.Warning) error {
	if len(broken) == 0 || !cfg.Links.FailOnBroken || cfg.Dev {
		return nil
	}
	return &builderr.Error{Stage: builderr.StageLinks, Err: &brokenLinksError{broken}}
}

// LogBrokenLinks prints a warning for each target of the broken links.
func LogBrokenLinks(broken []builderr.Warning) {
	for _, m := range brokenLinkMessages(broken) {
		log.Printf("warning: %s", m)
	}
}

// brokenLinkMessages describes each target of the broken links, with the pages
// that link to it. /team and /team/ are the same target, except when only one
// of them is a draft: with a draft's logo.svg, /logo.svg/ is still broken.
func brokenLinkMessages(broken []builderr.Warning) []string {
	type target struct {
		name  string
		draft bool
		pages []string // a line per page
		last  string   // the URL of the last one
	}
	var targets []*target
	type key struct {
		path  string
		draft bool
	}
	byKey := make(map[key]*target)
	for _, b := range broken {
		k := key{strings.Trim(b.Target, "/"), b.Draft}
		t := byKey[k]
		if t == nil {
			t = &target{name: b.Target, draft: b.Draft}
			byKey[k] = t
			targets = append(targets, t)
		}
		if n := len(t.pages); n > 0 && t.last == b.URL {
			t.pages[n-1] += ", " + b.Link
			continue
		}
		t.pages = append(t.pages, fmt.Sprintf("\n  %s (%s): %s", b.URL, b.Page, b.Link))
		t.last = b.URL
	}

	messages := make([]string, 0, len(targets))
	for _, t := range targets {
		name, pages := t.name, "1 page"
		if t.draft {
			name += " (a draft)"
		}
		if n := len(t.pages); n > 1 {
			pages = fmt.Sprintf("%d pages", n)
		}
		messages = append(messages, fmt.Sprintf("broken link to %s, from %s%s", name, pages, strings.Join(t.pages, "")))
	}
	return messages
}

// brokenLinksError fails a build with --fail-on-broken-links or
// links.failOnBroken.
type brokenLinksError struct {
	broken []builderr.Warning
}

func (e *brokenLinksError) Error() string {
	return "the site has broken links:\n" + strings.Join(brokenLinkMessages(e.broken), "\n")
}

// brokenLinks returns the broken links a build found, whether they failed it
// or not.
func brokenLinks(result *BuildResult, err error) []builderr.Warning {
	var e *brokenLinksError
	if errors.As(err, &e) {
		return e.broken
	}
	if err != nil || result == nil {
		return nil
	}
	return result.BrokenLinks
}
