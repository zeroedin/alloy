package cache

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/zeroedin/alloy/internal/links"
	"github.com/zeroedin/alloy/internal/validation"
)

// Cache manages content hashes and template usage tracking for
// incremental build detection. Passed in-memory between builds.
type Cache struct {
	hashes              map[string]string
	templates           map[string]map[string]bool // template path → set of page paths
	directoryData       map[string]map[string]bool // directory path → set of page paths
	virtualPages        map[string]bool            // RelPaths of pages injected by onPagesReady (issue #970)
	virtualDependencies map[string]map[string]bool // source path → set of virtual page RelPaths (issue #1058)
	pageDependencies    map[string]map[string]bool // dependency path → set of content page RelPaths (issue #1100)

	// frontMatterHashes holds a hash of each discovered page's front matter
	// block, so an incremental rebuild can tell a front matter change from a
	// body-only edit (issue #1320).
	frontMatterHashes map[string]string

	// taxonomyOutputs holds the output paths of the taxonomy pages the last
	// build wrote, so a rebuild can delete a term page no page uses any more
	// (issue #1347).
	taxonomyOutputs []string

	// pageOutputs holds the output paths of every page in the last build, each
	// with the page's source path, so a rebuild can delete those that no page
	// has any more (issue #1824). It's replaced, never changed.
	pageOutputs map[string]string

	// cascadeLoadFailed records that the build which produced this cache
	// couldn't load the _data.yaml cascade, so the pages it rendered have no
	// folder data (issue #1324).
	cascadeLoadFailed bool

	// contentHooksFailed records that the build which produced this cache
	// dropped an onContentLoaded or onDataCascadeReady hook's changes, so
	// the pages it rendered lack the hook's fields (issue #1457).
	contentHooksFailed bool

	// linkedPages holds every page of the site with its links from its last
	// render, so a rebuild can check pages it doesn't render (issue #1561).
	// draftOutputs holds the output paths that drafts would have, and
	// unwritten those that pages claim for a format the build doesn't write.
	// All three are replaced, never changed.
	linkedPages  []links.Page
	draftOutputs map[string]bool
	unwritten    map[string]bool

	// pluginOutputs holds the output paths that plugins added with
	// onBeforeValidation, which only a full build runs (issue #1561). It's
	// replaced, never changed.
	pluginOutputs []validation.OutputPathEntry

	// conflictPages holds the source paths of the pages whose output paths
	// conflicted in the build which produced this cache (issue #1758). It's
	// replaced, never changed.
	conflictPages map[string]bool
}

// New creates an empty cache with no entries.
func New() *Cache {
	return &Cache{
		hashes:              make(map[string]string),
		templates:           make(map[string]map[string]bool),
		directoryData:       make(map[string]map[string]bool),
		virtualPages:        make(map[string]bool),
		virtualDependencies: make(map[string]map[string]bool),
		pageDependencies:    make(map[string]map[string]bool),
		frontMatterHashes:   make(map[string]string),
	}
}

// SetHash records the content hash for a source file path.
// Empty keys are silently discarded — taxonomy pages have empty
// RelPath and the Build() hash loop would create a spurious entry.
func (c *Cache) SetHash(path, hash string) {
	if path == "" {
		return
	}
	c.hashes[path] = hash
}

// GetHash retrieves the stored content hash for a source file path.
// Returns empty string if no hash is stored.
func (c *Cache) GetHash(path string) string {
	return c.hashes[path]
}

// HasChanged returns true if the given hash differs from the stored
// hash for the path (or if no hash is stored). Used during rebuild
// to decide whether a file needs re-processing.
func (c *Cache) HasChanged(path, currentHash string) bool {
	stored, ok := c.hashes[path]
	if !ok {
		return true
	}
	return stored != currentHash
}

// Entries returns the number of stored content hashes.
func (c *Cache) Entries() int {
	return len(c.hashes)
}

// Clear removes all stored hashes and template tracking data.
func (c *Cache) Clear() {
	c.hashes = make(map[string]string)
	c.templates = make(map[string]map[string]bool)
	c.directoryData = make(map[string]map[string]bool)
	c.virtualPages = make(map[string]bool)
	c.virtualDependencies = make(map[string]map[string]bool)
	c.pageDependencies = make(map[string]map[string]bool)
	c.frontMatterHashes = make(map[string]string)
	c.taxonomyOutputs = nil
	c.linkedPages, c.draftOutputs, c.unwritten = nil, nil, nil
	c.pluginOutputs = nil
}

// Clone returns a deep copy of the cache. Used by BuildIncremental to
// carry forward hashes for unchanged pages without re-hashing them.
func (c *Cache) Clone() *Cache {
	cloned := New()
	for k, v := range c.hashes {
		cloned.hashes[k] = v
	}
	for k, v := range c.templates {
		cp := make(map[string]bool, len(v))
		for p, val := range v {
			cp[p] = val
		}
		cloned.templates[k] = cp
	}
	for k, v := range c.directoryData {
		cp := make(map[string]bool, len(v))
		for p, val := range v {
			cp[p] = val
		}
		cloned.directoryData[k] = cp
	}
	for k, v := range c.virtualPages {
		cloned.virtualPages[k] = v
	}
	for k, v := range c.virtualDependencies {
		cp := make(map[string]bool, len(v))
		for p, val := range v {
			cp[p] = val
		}
		cloned.virtualDependencies[k] = cp
	}
	for k, v := range c.pageDependencies {
		cp := make(map[string]bool, len(v))
		for p, val := range v {
			cp[p] = val
		}
		cloned.pageDependencies[k] = cp
	}
	for k, v := range c.frontMatterHashes {
		cloned.frontMatterHashes[k] = v
	}
	cloned.taxonomyOutputs = append([]string(nil), c.taxonomyOutputs...)
	cloned.pageOutputs = c.pageOutputs
	cloned.cascadeLoadFailed = c.cascadeLoadFailed
	cloned.contentHooksFailed = c.contentHooksFailed
	cloned.linkedPages, cloned.draftOutputs, cloned.unwritten = c.linkedPages, c.draftOutputs, c.unwritten
	cloned.pluginOutputs = c.pluginOutputs
	cloned.conflictPages = c.conflictPages
	return cloned
}

// SetFrontMatterHash records the hash of a page's front matter block
// (issue #1320). Empty keys are discarded, as in SetHash.
func (c *Cache) SetFrontMatterHash(path, hash string) {
	if path == "" {
		return
	}
	c.frontMatterHashes[path] = hash
}

// FrontMatterHashPaths returns the paths that have a front matter hash.
func (c *Cache) FrontMatterHashPaths() []string {
	paths := make([]string, 0, len(c.frontMatterHashes))
	for p := range c.frontMatterHashes {
		paths = append(paths, p)
	}
	return paths
}

// ClearFrontMatterHashes drops every front matter hash, so a build can record
// exactly the pages it discovered.
func (c *Cache) ClearFrontMatterHashes() {
	c.frontMatterHashes = make(map[string]string)
}

// FrontMatterHash returns the front matter hash recorded for a page, and
// whether one was recorded. A cache written before front matter hashes
// existed has none.
func (c *Cache) FrontMatterHash(path string) (string, bool) {
	h, ok := c.frontMatterHashes[path]
	return h, ok
}

// SetTaxonomyOutputs records the output paths of the taxonomy pages a build
// wrote (issue #1347).
func (c *Cache) SetTaxonomyOutputs(paths []string) {
	c.taxonomyOutputs = append([]string(nil), paths...)
}

// TaxonomyOutputs returns what SetTaxonomyOutputs recorded.
func (c *Cache) TaxonomyOutputs() []string {
	return append([]string(nil), c.taxonomyOutputs...)
}

// SetPageOutputs records the output paths of every page of the site, each with
// the page's source path. A path with none is one that a page had before, and
// that is still there (issue #1824).
func (c *Cache) SetPageOutputs(paths map[string]string) {
	c.pageOutputs = paths
}

// PageOutputs returns what SetPageOutputs recorded, or nil if it wasn't called.
// The caller must not change it.
func (c *Cache) PageOutputs() map[string]string {
	return c.pageOutputs
}

// SetCascadeLoadFailed records whether the build that produced this cache
// rendered its pages without folder data, because the _data.yaml cascade
// couldn't load (issue #1324). The next incremental rebuild that loads the
// cascade then renders every page.
func (c *Cache) SetCascadeLoadFailed(failed bool) {
	c.cascadeLoadFailed = failed
}

// CascadeLoadFailed reports what SetCascadeLoadFailed recorded.
func (c *Cache) CascadeLoadFailed() bool {
	return c.cascadeLoadFailed
}

// SetContentHooksFailed records whether the build that produced this cache
// dropped an onContentLoaded or onDataCascadeReady hook's changes: an
// error, a timeout, a wrong page count or an entry that matched no page
// (issue #1457). The next incremental rebuild then renders every page.
func (c *Cache) SetContentHooksFailed(failed bool) {
	c.contentHooksFailed = failed
}

// ContentHooksFailed reports what SetContentHooksFailed recorded.
func (c *Cache) ContentHooksFailed() bool {
	return c.contentHooksFailed
}

// SetLinks records every page of the site with its links, the output paths
// that drafts would have, and those that pages claim for a format the build
// doesn't write (issue #1561).
func (c *Cache) SetLinks(pages []links.Page, draftOutputs, unwritten map[string]bool) {
	c.linkedPages, c.draftOutputs, c.unwritten = pages, draftOutputs, unwritten
}

// Links returns what SetLinks recorded. The caller must not change it.
func (c *Cache) Links() (pages []links.Page, draftOutputs, unwritten map[string]bool) {
	return c.linkedPages, c.draftOutputs, c.unwritten
}

// SetPluginOutputs records the output paths that plugins added with
// onBeforeValidation (issue #1561).
func (c *Cache) SetPluginOutputs(entries []validation.OutputPathEntry) {
	c.pluginOutputs = entries
}

// PluginOutputs returns what SetPluginOutputs recorded. The caller must not
// change it.
func (c *Cache) PluginOutputs() []validation.OutputPathEntry {
	return c.pluginOutputs
}

// SetConflictPages records the pages, by source path, whose output paths
// conflicted (issue #1758). Only one page is written to such a path, so the
// next incremental rebuild renders them all again.
func (c *Cache) SetConflictPages(pages map[string]bool) {
	c.conflictPages = pages
}

// ConflictPages returns what SetConflictPages recorded. The caller must not
// change it.
func (c *Cache) ConflictPages() map[string]bool {
	return c.conflictPages
}

// HashContent computes a SHA-256 hex digest of the given content bytes.
func HashContent(content []byte) string {
	h := sha256.Sum256(content)
	return hex.EncodeToString(h[:])
}

// TrackTemplateUsage records that a page uses a specific template.
// Called during layout resolution to build the invalidation map.
func (c *Cache) TrackTemplateUsage(pagePath, templatePath string) {
	pages := c.templates[templatePath]
	if pages == nil {
		pages = make(map[string]bool)
		c.templates[templatePath] = pages
	}
	pages[pagePath] = true
}

// InvalidatedPages returns the list of page paths that need rebuilding
// because the given template changed. Returns nil if the template
// is not tracked.
func (c *Cache) InvalidatedPages(changedTemplate string) []string {
	pages, ok := c.templates[changedTemplate]
	if !ok {
		return nil
	}
	result := make([]string, 0, len(pages))
	for p := range pages {
		result = append(result, p)
	}
	return result
}

// ShouldSkipFile returns true if the file content hash matches the stored hash,
// meaning the file has not changed and can be skipped entirely (no re-parse, no re-render).
func (c *Cache) ShouldSkipFile(path string, currentContent []byte) bool {
	currentHash := HashContent(currentContent)
	return !c.HasChanged(path, currentHash)
}

// IsConfigChanged returns true if the config hash differs from the stored hash.
// A config change triggers a full rebuild of all pages.
func (c *Cache) IsConfigChanged(configHash string) bool {
	return c.HasChanged("__config__", configHash)
}

// InvalidatedByGlobalData returns all page paths that need rebuilding when
// global data (data/ directory files) changes.
func (c *Cache) InvalidatedByGlobalData() []string {
	paths := make([]string, 0, len(c.hashes))
	for p := range c.hashes {
		paths = append(paths, p)
	}
	return paths
}

// InvalidatedByDirectoryData returns page paths that need rebuilding when
// a directory's _data.yaml changes. Only pages in that directory are affected.
func (c *Cache) InvalidatedByDirectoryData(dirPath string) []string {
	pages, ok := c.directoryData[dirPath]
	if !ok {
		return nil
	}
	result := make([]string, 0, len(pages))
	for p := range pages {
		result = append(result, p)
	}
	return result
}

// TrackDirectoryData records that pages in a directory depend on that directory's _data.yaml.
func (c *Cache) TrackDirectoryData(pagePath, dirPath string) {
	pages := c.directoryData[dirPath]
	if pages == nil {
		pages = make(map[string]bool)
		c.directoryData[dirPath] = pages
	}
	pages[pagePath] = true
}

// TrackVirtualPage records a RelPath as a virtual page injected by
// onPagesReady. Used by BuildIncremental to pre-populate renderRelPaths
// on the next rebuild so virtual pages aren't filtered out (issue #970).
func (c *Cache) TrackVirtualPage(relPath string) {
	c.virtualPages[relPath] = true
}

// ClearVirtualPages removes all virtual page tracking and dependency
// tracking without affecting content hashes or template tracking.
// Called before re-populating virtual pages after each build so stale
// entries don't persist.
func (c *Cache) ClearVirtualPages() {
	c.virtualPages = make(map[string]bool)
	c.virtualDependencies = make(map[string]map[string]bool)
}

// VirtualPagePaths returns all RelPaths tracked as virtual pages.
// Returns an empty (non-nil) slice when no virtual pages are tracked.
func (c *Cache) VirtualPagePaths() []string {
	result := make([]string, 0, len(c.virtualPages))
	for p := range c.virtualPages {
		result = append(result, p)
	}
	return result
}

// TrackVirtualDependency records that a virtual page depends on a source
// file outside the content directory. Builds a reverse map so
// InvalidatedVirtualPages can return all virtual pages affected by a
// source file change (issue #1058).
func (c *Cache) TrackVirtualDependency(virtualRelPath, sourcePath string) {
	pages := c.virtualDependencies[sourcePath]
	if pages == nil {
		pages = make(map[string]bool)
		c.virtualDependencies[sourcePath] = pages
	}
	pages[virtualRelPath] = true
}

// InvalidatedVirtualPages returns the virtual page RelPaths that depend
// on the given source file. Returns nil if no virtual page tracks the
// given source file as a dependency (issue #1058).
func (c *Cache) InvalidatedVirtualPages(changedFile string) []string {
	pages, ok := c.virtualDependencies[changedFile]
	if !ok {
		return nil
	}
	result := make([]string, 0, len(pages))
	for p := range pages {
		result = append(result, p)
	}
	return result
}

// TrackDependency records that a content page depends on an external file.
// Builds a reverse map so PagesForDependency can return all pages affected
// by a source file change (issue #1100).
func (c *Cache) TrackDependency(pageRelPath, depPath string) {
	if pageRelPath == "" {
		return
	}
	pages := c.pageDependencies[depPath]
	if pages == nil {
		pages = make(map[string]bool)
		c.pageDependencies[depPath] = pages
	}
	pages[pageRelPath] = true
}

// UntrackPageDependencies removes a single page from every dependency set.
// Used by BuildIncremental to clear stale deps for pages being re-rendered
// without wiping deps for skipped pages (issue #1100).
func (c *Cache) UntrackPageDependencies(pageRelPath string) {
	for depPath, pages := range c.pageDependencies {
		delete(pages, pageRelPath)
		if len(pages) == 0 {
			delete(c.pageDependencies, depPath)
		}
	}
}

// PagesForDependency returns the content page RelPaths that depend on the
// given external file. Returns nil if no page tracks the given file as a
// dependency (issue #1100).
func (c *Cache) PagesForDependency(depPath string) []string {
	pages, ok := c.pageDependencies[depPath]
	if !ok {
		return nil
	}
	result := make([]string, 0, len(pages))
	for p := range pages {
		result = append(result, p)
	}
	return result
}

// ClearDependencies resets all content page dependency tracking without
// affecting content hashes, template tracking, or virtual page tracking.
// Called before re-tracking dependencies on each build so stale entries
// from previous builds do not persist (issue #1100).
func (c *Cache) ClearDependencies() {
	c.pageDependencies = make(map[string]map[string]bool)
}
