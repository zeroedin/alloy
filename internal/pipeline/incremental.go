package pipeline

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/cache"
	"github.com/zeroedin/alloy/internal/cascade"
	"github.com/zeroedin/alloy/internal/collection"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/i18n"
	"github.com/zeroedin/alloy/internal/output"
	"github.com/zeroedin/alloy/internal/permalink"
	"github.com/zeroedin/alloy/internal/plugin"
	"github.com/zeroedin/alloy/internal/sitetime"
	"github.com/zeroedin/alloy/internal/ssr"
	"github.com/zeroedin/alloy/internal/static"
	tmpl "github.com/zeroedin/alloy/internal/template"
	"github.com/zeroedin/alloy/internal/validation"
)

// BuildIncremental renders only pages that have changed since the previous
// build (per the cache) or were invalidated by a layout/data change.
// Used by alloy dev for incremental rebuilds on file watcher events.
// When contentMap is nil, content is discovered from the filesystem.
// If previousCache is nil, all pages are rendered (equivalent to full build).
// It writes .alloy/build-errors.json, whether or not the rebuild passed,
// unless contentMap gives the content.
func BuildIncremental(cfg *config.Config, contentMap map[string]string, previousCache *cache.Cache, changedFiles []string, opts ...BuildOptions) (*BuildResult, error) {
	result, err := runBuildIncremental(cfg, contentMap, previousCache, changedFiles, opts...)
	err = HideHeaderValues(cfg, err)
	if contentMap == nil && cfg.ProjectRoot != "" {
		errs := []error{err}
		if result != nil {
			// Errors that don't stop a rebuild: a broken data file and
			// output path conflicts.
			errs = append(errs, result.Errors...)
		} else if len(opts) == 1 {
			errs = append(errs, HideHeaderValues(cfg, opts[0].PipelineState.RecheckData(cfg)))
		}
		WriteBuildErrors(cfg.ProjectRoot, brokenLinks(result, err), errs...)
	}
	return result, err
}

func runBuildIncremental(cfg *config.Config, contentMap map[string]string, previousCache *cache.Cache, changedFiles []string, opts ...BuildOptions) (*BuildResult, error) {
	if len(opts) > 1 {
		return nil, fmt.Errorf("accepts at most one BuildOptions value, got %d", len(opts))
	}

	start := time.Now()

	var options BuildOptions
	if len(opts) == 1 {
		options = opts[0]
	}
	reporter := options.Reporter

	config.ApplyDefaults(cfg)

	if contentMap != nil && len(contentMap) == 0 {
		return &BuildResult{
			OutputDir:  cfg.Build.Output,
			PageCount:  0,
			SSRSkipped: cfg.SSR == nil || options.SkipSSR,
			Duration:   time.Since(start),
		}, nil
	}

	var allPages []*content.Page
	var incrementalPassthroughs []static.PlannedCopy
	contentDir := resolveDir(cfg.ProjectRoot, cfg.Structure.Content)
	fsMode := contentMap == nil // the content is that of the project directory

	if !fsMode {
		// Test mode: create temp directory with content files
		tmpDir, err := os.MkdirTemp("", "alloy-incremental-*")
		if err != nil {
			return nil, fmt.Errorf("failed to create temp dir: %w", err)
		}
		defer os.RemoveAll(tmpDir)

		for path, body := range contentMap {
			fullPath := filepath.Join(tmpDir, path)
			if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
				return nil, fmt.Errorf("failed to create dir for %s: %w", path, err)
			}
			if err := os.WriteFile(fullPath, []byte(body), 0644); err != nil {
				return nil, fmt.Errorf("failed to write %s: %w", path, err)
			}
		}

		contentDir = filepath.Join(tmpDir, "content")
	}

	// The site is built by language, as in Build (issue #1823). Which pages to
	// render is decided for the whole site, so batches goes with allPages.
	siteLangs, err := i18n.SiteLanguages(cfg, contentDir)
	if err != nil {
		return nil, err
	}
	langCodes := languageCodes(siteLangs)
	var batches []*siteBatch
	for _, batch := range newSiteBatches(siteLangs) {
		files, err := batch.discover(contentDir, cfg.Content.Formats)
		if err != nil {
			if batch.lang != nil && errors.Is(err, fs.ErrNotExist) {
				continue // a language without a folder
			}
			return nil, fmt.Errorf("content discovery: %w", err)
		}
		// Colocated files are discovered here, not just pages: an incremental
		// rebuild must re-check the claims it changes (PLAN.md §Pre-Build
		// Validation, dev mode), and a colocated file claiming a page's output
		// path is the case that silently loses a page (issue #1238).
		incrementalPassthroughs = append(incrementalPassthroughs, files...)
		batches = append(batches, batch)
	}
	allPages = allBatchPages(batches)

	// Front matter hashes of every discovered page, taken before lifecycle
	// filtering and pagination change the page list (issue #1320).
	frontMatterHashes := make(map[string]string, len(allPages))
	for _, page := range allPages {
		frontMatterHashes[page.RelPath] = frontMatterHash(page)
	}

	// Determine which pages need rebuilding
	var pagesToRender []*content.Page
	skipped := 0
	layoutInvalidated := make(map[string]bool)
	untrackedPartial := false

	if previousCache == nil {
		// No cache — render everything
		pagesToRender = allPages
	} else {
		// Check for layout changes in changedFiles
		layoutsDir := cfg.Structure.Layouts
		if layoutsDir == "" {
			layoutsDir = "layouts"
		}
		layoutPrefix := filepath.ToSlash(layoutsDir) + "/"
		var layoutChanges []string
		for _, f := range changedFiles {
			if strings.HasPrefix(filepath.ToSlash(f), layoutPrefix) {
				layoutChanges = append(layoutChanges, filepath.ToSlash(f))
			}
		}

		// Find pages invalidated by layout changes
		for _, layoutPath := range layoutChanges {
			pages := previousCache.InvalidatedPages(layoutPath)
			if pages == nil {
				untrackedPartial = true
			}
			for _, p := range pages {
				layoutInvalidated[p] = true
			}
		}

		// Find pages invalidated by dependency changes (issue #1100).
		// For each changed file, check if any content pages declared it
		// as a dependency via addDependencies. Dependency-invalidated
		// pages are rebuilt even if their own content hash is unchanged.
		depInvalidated := make(map[string]bool)
		for _, f := range changedFiles {
			depPages := previousCache.PagesForDependency(filepath.ToSlash(f))
			for _, p := range depPages {
				depInvalidated[p] = true
			}
		}

		// The pages of a conflict: once it's gone, each has to be at its
		// address again (issue #1758).
		inConflict := previousCache.ConflictPages()

		if untrackedPartial {
			pagesToRender = allPages
		} else {
			for _, page := range allPages {
				// Page invalidated by layout change?
				if layoutInvalidated[page.RelPath] {
					pagesToRender = append(pagesToRender, page)
					continue
				}
				// Page invalidated by dependency change? (issue #1100)
				if depInvalidated[page.RelPath] {
					pagesToRender = append(pagesToRender, page)
					continue
				}
				if inConflict[page.RelPath] {
					pagesToRender = append(pagesToRender, page)
					continue
				}
				// Content changed?
				var contentBytes []byte
				if fsMode {
					contentBytes = page.Content
				} else {
					contentPrefix := cfg.Structure.Content
					if contentPrefix == "" {
						contentPrefix = "content"
					}
					contentBytes = []byte(contentMap[filepath.ToSlash(filepath.Join(contentPrefix, page.RelPath))])
				}
				if !previousCache.ShouldSkipFile(page.RelPath, contentBytes) {
					pagesToRender = append(pagesToRender, page)
					continue
				}
				// Unchanged — skip
				skipped++
			}
		}
	}

	// Reuse caller-provided pipeline state, or initialize from scratch
	ps := options.PipelineState
	if ps == nil {
		registry, hooks, pluginWarnings := DiscoverPlugins(cfg)
		for _, w := range pluginWarnings {
			log.Printf("warning: %s", w)
		}
		// A plugin that fails to load fails the build (issue #1468).
		if errs := registry.LoadErrors(); len(errs) > 0 {
			registry.Close()
			return nil, errors.Join(errs...)
		}
		var psErr error
		ps, psErr = InitPipelineState(cfg, registry, hooks)
		if psErr != nil {
			return nil, psErr
		}
	}

	// Inject site data into plugin runtimes (issue #339).
	// Skip when PipelineState was provided by the caller — site data was
	// already injected during the initial full build, avoiding repeated
	// JSON serialization on every incremental rebuild.
	if options.PipelineState == nil && ps.Registry != nil {
		for _, rt := range ps.Registry.Runtimes() {
			if err := rt.SetSiteData(ps.SiteData); err != nil {
				log.Printf("warning: setting site data for plugin: %v", err)
			}
		}
	}

	// Pick up _data.yaml edits (issue #1306). alloy dev keeps one
	// PipelineState for the whole session, and InitPipelineState reads the
	// cascade only once. Reading it again on every rebuild means a page always
	// renders with the folder data on disk, also after a full Build in
	// between, which doesn't touch ps. Then re-render every page in the folder
	// of a changed _data.yaml, and below it, since their own content hash is
	// unchanged. After a build that couldn't load the cascade, the pages it
	// rendered had no folder data, so the first rebuild that loads it again
	// renders every page. That build's own result travels in its cache
	// (issue #1324), so a file fixed while it ran still counts as broken.
	cascadeRecovered := false
	loadFailed := ps.cascadeLoadFailed // a fresh state's own read
	pendingInState := false
	if fsMode && options.PipelineState != nil {
		pendingInState = ps.cascadeLoadFailed
		loadFailed = !reloadCascadeData(cfg, ps)
		if loadFailed {
			ps.cascadeLoadFailed = true
		}
	}
	if fsMode {
		prevFailed := previousCache != nil && previousCache.CascadeLoadFailed()
		cascadeRecovered = !loadFailed && (pendingInState || prevFailed)
		if previousCache != nil && !untrackedPartial {
			if cascadeRecovered {
				pagesToRender = allPages
				skipped = 0
			} else {
				var added int
				pagesToRender, added = addPagesUnderDirs(pagesToRender, allPages, changedCascadeDirs(cfg, changedFiles))
				skipped -= added
			}
		}
	}

	// List and tag pages stay current (issue #1320). A page that lists other
	// pages reads their front matter, and nothing records which pages read
	// what. So on a site with a collection or a taxonomy, a front matter
	// change or an added or removed page re-renders every page and
	// regenerates the taxonomy pages, as a full build does.
	//
	// An onContentLoaded or onDataCascadeReady hook can also build a field
	// from a page's body, such as an excerpt, and lists show it. With either
	// hook, whatever its pages: scope, a body-only edit counts too
	// (issue #1437). Only pages that pass the lifecycle filter count: the
	// others are never rendered, so they never get a stored hash. The filter
	// below uses the same time, so both agree on which pages are published.
	lifecycleNow := sitetime.Now()
	listsStale := false
	if fsMode && previousCache != nil &&
		(len(changedFrontMatter(previousCache, frontMatterHashes)) > 0 ||
			(hasContentHooks(ps.Hooks) &&
				contentChanged(previousCache, content.FilterByLifecycle(allPages, lifecycleNow, cfg.IncludeDrafts)))) &&
		(len(cfg.Collections) > 0 || len(cfg.Taxonomies) > 0 ||
			collection.HasCollection(buildPermalinkCfg(ps), collectionNames(cfg))) {
		listsStale = true
		pagesToRender = allPages
		skipped = 0
	}

	// After a build that dropped an onContentLoaded or onDataCascadeReady
	// hook's changes, the pages it rendered lack the hook's fields, and so
	// do the lists that show them. Re-render every page and regenerate the
	// taxonomy pages, whatever the collections, until a rebuild applies
	// every content hook's changes (issue #1457).
	if previousCache != nil && previousCache.ContentHooksFailed() {
		listsStale = true
		pagesToRender = allPages
		skipped = 0
	}

	// Reload site data when data directory files have changed (issue #717).
	// The full Build() path loads data anew each invocation; the incremental
	// path reuses PipelineState from server startup, so data edits are
	// invisible to processPagination unless we reload here.
	dataDir := cfg.Structure.Data
	if dataDir == "" {
		dataDir = "data"
	}
	dataPrefix := filepath.ToSlash(dataDir) + "/"
	// After a failed reload, every rebuild tries again: the error can be about
	// a file outside the data directory, which isn't watched (issue #1608).
	hasDataChange := ps.dataPending
	for _, f := range changedFiles {
		if strings.HasPrefix(filepath.ToSlash(f), dataPrefix) {
			hasDataChange = true
			break
		}
	}
	if hasDataChange {
		freshData, err := loadSiteData(cfg)
		// freshData is nil with no error when the data directory is
		// missing or holds no data files. A missing directory means no
		// data files, and the sources still come back (issue #1402).
		dataDirGone := false
		if err == nil && freshData == nil {
			if _, statErr := os.Stat(resolveDir(cfg.ProjectRoot, dataDir)); os.IsNotExist(statErr) {
				dataDirGone = true
			}
		}
		ps.dataErr, ps.dataPending = err, err != nil
		if err != nil {
			log.Printf("warning: reloading site data: %v%s", err, builderr.Describe(err, cfg.ProjectRoot).Details())
		} else if freshData != nil || dataDirGone {
			if freshData == nil {
				freshData = make(map[string]interface{})
			}
			// Every key loaded is a data file's. The sources aren't fetched
			// again: each goes back as last fetched, before onDataFetched,
			// so the hook below changes it once. A source whose as is a
			// data file's key replaces that file's data and counts as a
			// source (issues #1396, #1402).
			ps.dataFileKeys = topLevelKeys(freshData)
			for k, v := range ps.SourceData {
				freshData[k] = v
				delete(ps.dataFileKeys, k)
			}
			ps.SiteData = freshData
			if ps.Hooks != nil && ps.Hooks.HasHooks(plugin.OnDataFetched) {
				dataResult, hookErr := ps.Hooks.RunWithTimeout(plugin.OnDataFetched, ps.SiteData)
				if hookErr != nil {
					log.Printf("warning: plugin hook onDataFetched after data reload: %v", hookErr)
				} else {
					applyDataFetched(ps.SiteData, dataResult)
					markDataOrigins(ps.SiteData, ps.dataFileKeys)
				}
			}
			if ps.Registry != nil {
				for _, rt := range ps.Registry.Runtimes() {
					if err := rt.SetSiteData(ps.SiteData); err != nil {
						log.Printf("warning: updating plugin site data after reload: %v", err)
					}
				}
			}
			var hookErr error
			ps.TemplateData, hookErr = runAfterValidation(ps.Hooks, ps.OutputClaims, ps.SiteData, ps.dataFileKeys)
			if hookErr != nil {
				log.Printf("warning: plugin hook onAfterValidation after data reload: %v", hookErr)
			}
		}
		// Otherwise the directory exists but holds no recognized data
		// files; keep the data as it was so pagination doesn't break.
	}

	plRenderer := newPermalinkRenderer(ps.Engine)
	permalinkCfg := buildPermalinkCfg(ps)
	layoutsDir := resolveDir(cfg.ProjectRoot, cfg.Structure.Layouts)

	// The output paths of the drafts that alloy dev --no-drafts leaves out
	// (issue #1561).
	drafts := make(map[string]bool)
	for _, batch := range batches {
		if !cfg.IncludeDrafts {
			maps.Copy(drafts, draftOutputs(batch.pages, ps, layoutsDir, permalinkCfg, func(page *content.Page) (string, error) {
				return batch.pageURL(page, ps, plRenderer)
			}))
		}
		batch.pages = content.FilterByLifecycle(batch.pages, lifecycleNow, cfg.IncludeDrafts)
	}
	allPages = allBatchPages(batches)

	// Re-filter pagesToRender against lifecycle-filtered allPages
	filtered := make(map[*content.Page]bool, len(allPages))
	for _, p := range allPages {
		filtered[p] = true
	}
	var filteredToRender []*content.Page
	for _, p := range pagesToRender {
		if filtered[p] {
			filteredToRender = append(filteredToRender, p)
		}
	}
	pagesToRender = filteredToRender

	// Discovered page RelPaths, before onPagesReady can inject virtual pages.
	// Used below to identify which pages are virtual.
	discoveredPaths := make(map[string]bool, len(allPages))
	for _, batch := range batches {
		for _, page := range batch.pages {
			url, err := batch.pageURL(page, ps, plRenderer)
			if err != nil {
				return nil, permalinkError(page, fmt.Errorf("permalink resolution: %s: %w", page.RelPath, err))
			}
			page.URL = url
			discoveredPaths[page.RelPath] = true
		}
		if err := batch.prepare(cfg, ps, permalinkCfg); err != nil {
			return nil, err
		}
	}
	allPages = allBatchPages(batches)

	// Invalidate paginated pages that reference site.data — their content
	// hash is unchanged but their data source has, so they must re-render.
	// Their pagination can come from a _data.yaml, which they have now.
	repaginated := make(map[string]bool)
	if hasDataChange {
		for _, page := range allPages {
			if paginationRaw, ok := page.FrontMatter["pagination"]; ok {
				if pm, ok := paginationRaw.(map[string]interface{}); ok {
					if dataRef, ok := pm["data"].(string); ok && strings.HasPrefix(dataRef, "site.data.") {
						pagesToRender = append(pagesToRender, page)
						repaginated[page.RelPath] = true
					}
				}
			}
		}
	}

	// Track which RelPaths need rendering before pagination expands them
	renderRelPaths := make(map[string]bool, len(pagesToRender))
	for _, p := range pagesToRender {
		renderRelPaths[p.RelPath] = true
	}

	// Add virtual pages to renderRelPaths with dependency awareness
	// (issue #1058). On initial builds (nil cache), render all virtual
	// pages. On incremental rebuilds, consult each virtual page's
	// Dependencies field:
	//   - nil Dependencies → always render (safe fallback; unknown deps)
	//   - empty Dependencies → skip (tracked, no file deps to invalidate)
	//   - non-empty Dependencies → render only if a dep is in changedFiles
	// Also re-render when a layout change invalidates the page, or when
	// the page is new (not in previous cache).
	changedSet := make(map[string]bool, len(changedFiles))
	for _, f := range changedFiles {
		changedSet[filepath.ToSlash(f)] = true
	}
	previousVirtualSet := make(map[string]bool)
	if previousCache != nil {
		for _, relPath := range previousCache.VirtualPagePaths() {
			previousVirtualSet[relPath] = true
		}
	}
	for _, p := range allPages {
		if discoveredPaths[p.RelPath] {
			continue
		}
		if previousCache == nil {
			renderRelPaths[p.RelPath] = true
			continue
		}
		if !previousVirtualSet[p.RelPath] {
			renderRelPaths[p.RelPath] = true
			continue
		}
		// Cascade recovery renders every page (issue #1306): a plugin may
		// have built this one from pages that had no folder data.
		if cascadeRecovered || listsStale || untrackedPartial || layoutInvalidated[p.RelPath] ||
			previousCache.ConflictPages()[p.RelPath] {
			renderRelPaths[p.RelPath] = true
			continue
		}
		if p.Dependencies == nil {
			renderRelPaths[p.RelPath] = true
			continue
		}
		for _, dep := range p.Dependencies {
			if changedSet[dep] {
				renderRelPaths[p.RelPath] = true
				break
			}
		}
	}

	// A page that has no file at its address yet, or another page's, is
	// rendered too, whatever changed: one that was deleted and is back with the
	// same text, or one from a plugin that moved (issue #1824).
	isAtNewAddress := func(p *content.Page) bool {
		if !fsMode || loadFailed || previousCache == nil || previousCache.PageOutputs() == nil || !output.ShouldWrite(p.URL) {
			return false
		}
		owner, ok := previousCache.PageOutputs()[output.ComputeOutputPath(p.URL)]
		return !ok || owner != p.RelPath
	}

	// A page's translations can show its title and link to its address. So
	// they're rendered with it when its front matter or its folder's data
	// changes, and when it comes or goes, but not for new text (issue #1823).
	// A plugin's page can have new front matter each time it's rendered, and
	// new data can move, add or drop the pages that pagination makes.
	if fsMode && previousCache != nil && len(siteLangs) > 1 {
		isLang := make(map[string]bool, len(langCodes))
		for _, code := range langCodes {
			isLang[code] = true
		}
		changed := make(map[string]bool)
		for _, relPath := range changedFrontMatter(previousCache, frontMatterHashes) {
			changed[i18n.TranslationPath(relPath, isLang)] = true
		}
		gone := maps.Clone(previousVirtualSet)
		for _, relPath := range previousCache.PageOutputs() {
			gone[relPath] = true // such as one that has expired since
		}
		folders := changedCascadeDirs(cfg, changedFiles)
		for _, p := range allPages {
			delete(gone, p.RelPath)
			if isUnderDirs(p, folders) || isAtNewAddress(p) || repaginated[p.RelPath] || (!discoveredPaths[p.RelPath] && renderRelPaths[p.RelPath]) {
				changed[i18n.TranslationPath(p.RelPath, isLang)] = true
			}
		}
		for relPath := range gone {
			changed[i18n.TranslationPath(relPath, isLang)] = true
		}
		for _, p := range allPages {
			if changed[i18n.TranslationPath(p.RelPath, isLang)] && !renderRelPaths[p.RelPath] {
				renderRelPaths[p.RelPath] = true
				if discoveredPaths[p.RelPath] {
					skipped--
				}
			}
		}
	}

	// Capture content hashes before pagination — virtual pages have nil
	// Content, so the cache must use the original discovered page's bytes.
	prePageContentHash := make(map[string]string, len(allPages))
	for _, p := range allPages {
		if len(p.Content) > 0 {
			prePageContentHash[p.RelPath] = cache.HashContent(p.Content)
		}
	}

	for _, batch := range batches {
		if err := batch.paginate(cfg, ps); err != nil {
			return nil, err
		}
	}
	allPages = allBatchPages(batches)

	// Rebuild pagesToRender from post-pagination allPages so virtual pages
	// generated from a changed source page are included.
	pagesToRender = nil
	moved := make(map[string]bool) // by source path, which paginated pages share
	for _, batch := range batches {
		for _, p := range batch.pages {
			if !renderRelPaths[p.RelPath] {
				if !isAtNewAddress(p) {
					continue
				}
				if discoveredPaths[p.RelPath] && !moved[p.RelPath] {
					moved[p.RelPath] = true
					skipped--
				}
			}
			batch.toRender = append(batch.toRender, p)
		}
		pagesToRender = append(pagesToRender, batch.toRender...)
	}

	templateData := ps.TemplateData
	if templateData == nil {
		templateData = ps.SiteData
	}
	templateUsage := make(map[string][]string)
	siteContext := RenderContext{
		Cfg:           cfg,
		SiteData:      templateData,
		LangContexts:  siteLangs,
		Pages:         allPages,
		Engine:        ps.Engine,
		TemplateUsage: templateUsage,
		LayoutCache:   make(map[string]tmpl.Template),
		PermalinkCfg:  permalinkCfg,
		Registry:      ps.Registry,
		State:         ps,
		SitePages:     tmpl.NewSitePages(),
	}
	var rendered []string
	for _, batch := range batches {
		rc := batch.renderContext(siteContext)
		batchRendered, err := renderPages(batch.toRender, rc, nil)
		if err != nil {
			return nil, err
		}
		rendered = append(rendered, batchRendered...)
		siteContext.Goldmark = rc.Goldmark // one for all batches, as in Build
	}
	// onContentLoaded gets every page's rendered body, as in a full build
	// (issue #1377), so render the bodies of the other pages too. They don't
	// count as rendered: only pagesToRender go on to their layout.
	if ps.Hooks != nil && ps.Hooks.HasHooks(plugin.OnContentLoaded) {
		for _, batch := range batches {
			if _, err := renderPages(pagesNotIn(batch.pages, batch.toRender), batch.renderContext(siteContext), nil); err != nil {
				return nil, err
			}
		}
	}

	// Build in-memory cache early so dependency tracking hooks can populate
	// it. Clone previous cache (preserves skipped page hashes). Hashes and
	// template tracking are added after rendering.
	var buildCache *cache.Cache
	if previousCache != nil {
		buildCache = previousCache.Clone()
	} else {
		buildCache = cache.New()
	}
	// The pages this rebuild renders have folder data only if the cascade
	// loaded (issue #1324). A full render after recovery leaves no page
	// without it, and a failed load keeps the recovery pending.
	buildCache.SetCascadeLoadFailed(loadFailed)
	// Record exactly the pages discovered now, so the next rebuild sees a
	// page added or removed since (issue #1320).
	buildCache.ClearFrontMatterHashes()
	for relPath, h := range frontMatterHashes {
		buildCache.SetFrontMatterHash(relPath, h)
	}

	// Clear content page dependencies only for pages being re-rendered.
	// Hooks will re-track deps for these pages; skipped pages retain their
	// deps from the cloned previous cache (issue #1100).
	for _, page := range pagesToRender {
		buildCache.UntrackPageDependencies(page.RelPath)
	}

	// Lifecycle hooks between passes — mirrors Build() flow (issue #731).
	// Warning-only errors: dev server resilience (Build() returns fatal errors).
	// onContentLoaded and onDataCascadeReady run on every page, as in a full
	// build: each page is read from disk again, so a page they skipped would
	// lose what they add (issue #1377). onContentTransformed changes only a
	// page's own output, so it runs on the pages this rebuild re-renders.
	hookPages := allPages
	// hooksFailed records whether a content hook's changes were dropped,
	// so the next rebuild re-renders everything (issue #1457). A timeout
	// shows only as a new registry warning, with the pre-hook payload.
	hooksFailed := false
	if ps.Hooks != nil {
		warningsBefore := len(ps.Hooks.Warnings())
		if ps.Hooks.HasHooks(plugin.OnContentLoaded) {
			contentScope := computeUnionScope(ps.Hooks.ScopeFor(plugin.OnContentLoaded))
			contentPayload := serializePagesForHook(hookPages, contentScope)
			contentResult, hookErr := ps.Hooks.RunWithTimeout(plugin.OnContentLoaded, contentPayload)
			if hookErr != nil {
				log.Printf("warning: plugin hook onContentLoaded: %v", hookErr)
				hooksFailed = true
			} else if returnedPages, ok := contentResult.([]interface{}); ok {
				if len(returnedPages) != len(contentPayload) {
					log.Printf("warning: plugin hook onContentLoaded: returned %d pages but input had %d; ignoring mutations", len(returnedPages), len(contentPayload))
					hooksFailed = true
				} else {
					// Each entry goes to the page with its path and url
					// (issue #1391). An entry that can't be placed drops
					// all of this hook's changes, as a count mismatch does.
					matches, matchErr := matchHookEntries(hookPages, pagePayloadKeys(contentPayload), returnedPages)
					if matchErr != nil {
						log.Printf("warning: plugin hook onContentLoaded: %v; ignoring mutations", matchErr)
						hooksFailed = true
					} else {
						for n, rp := range returnedPages {
							applyContentLoadedEntry(hookPages[matches[n]], rp)
						}
					}
				}
			}
		}
		if ps.Hooks.HasHooks(plugin.OnDataCascadeReady) {
			cascadeScope := computeUnionScope(ps.Hooks.ScopeFor(plugin.OnDataCascadeReady))
			cascadePayload := serializePagesForCascadeHook(hookPages, cascadeScope)
			cascadeResult, hookErr := ps.Hooks.RunWithTimeout(plugin.OnDataCascadeReady, cascadePayload)
			if hookErr != nil {
				log.Printf("warning: plugin hook onDataCascadeReady: %v", hookErr)
				hooksFailed = true
			} else if returnedPages, ok := cascadeResult.([]interface{}); ok {
				if len(returnedPages) != len(cascadePayload) {
					log.Printf("warning: plugin hook onDataCascadeReady: returned %d pages but input had %d; ignoring mutations", len(returnedPages), len(cascadePayload))
					hooksFailed = true
				} else {
					// Each entry goes to the page with its path and url
					// (issue #1391). An entry that can't be placed drops
					// all of this hook's changes, as a count mismatch does.
					matches, matchErr := matchHookEntries(hookPages, cascadePayloadKeys(cascadePayload), returnedPages)
					if matchErr != nil {
						log.Printf("warning: plugin hook onDataCascadeReady: %v; ignoring mutations", matchErr)
						hooksFailed = true
					} else {
						for n, rp := range returnedPages {
							applyCascadeEntry(hookPages[matches[n]], rp)
						}
					}
				}
			}
		}
		if len(ps.Hooks.Warnings()) > warningsBefore {
			hooksFailed = true
		}
	}
	if len(langCodes) > 1 {
		if err := i18n.LinkTranslations(allPages, langCodes); err != nil {
			log.Printf("warning: translation linking: %v", err)
		}
	}
	if ps.Hooks != nil {
		if err := fireContentTransformedHooks(pagesToRender, ps.Hooks, buildCache); err != nil {
			log.Printf("warning: plugin hook onContentTransformed: %v", err)
		}
	}
	buildCache.SetContentHooksFailed(hooksFailed)

	// The lists of pages were built before the hooks above: show what they
	// added (issue #1385).
	for _, batch := range batches {
		refreshListMaps(batch.listMaps, batch.paged)
	}

	// Pass 2: layout resolution + rendering (issue #628). A new site.pages
	// list for this pass: the hooks above may have changed pages
	// (issue #1360).
	siteContext.SitePages = tmpl.NewSitePages()
	// Regenerate the taxonomy pages when list pages are stale (issue #1320),
	// when their layout changed (issue #1830), or when every page re-renders (a
	// partial changed, cascade recovery, no cache), as Build does after
	// rendering. They are written with the other pages.
	// With no previous cache every page renders, so the taxonomy pages are
	// generated too, as in a full build.
	noCache := fsMode && previousCache == nil
	taxonomiesStale := listsStale || layoutInvalidated[taxonomyPagesKey] || untrackedPartial || cascadeRecovered || noCache
	taxonomiesRegenerated := taxonomiesStale && cfg.Taxonomies != nil && ps.Engine != nil
	var regeneratedTaxonomies []*content.Page
	for _, batch := range batches {
		rc := batch.renderContext(siteContext)
		for _, page := range batch.toRender {
			layoutPath, err := tmpl.ResolveLayout(page, layoutsDir, permalinkCfg)
			if err != nil {
				// A layout the page names (front matter or _data.yaml cascade)
				// that doesn't exist fails the build (issue #1296).
				if namesLayout(page) {
					return nil, pageError(page, err)
				}
				continue
			}
			if layoutPath == "" {
				continue
			}
			if err := renderPageThroughLayouts(page, layoutPath, layoutsDir, rc); err != nil {
				return nil, err
			}
			if err := renderPageFormats(page, layoutsDir, rc); err != nil {
				return nil, err
			}
		}
		if taxonomiesRegenerated {
			taxPages, err := generateTaxonomyPages(batch.Taxonomies, layoutsDir, rc, batch.lang)
			if err != nil {
				return nil, err
			}
			regeneratedTaxonomies = append(regeneratedTaxonomies, taxPages...)
		}
	}
	pagesToRender = append(pagesToRender, regeneratedTaxonomies...)

	// Dispatch onPageRendered, onFormatRendered, and single-format writeback.
	// Incremental builds log warnings instead of returning fatal errors.
	_ = dispatchPostRenderHooks(pagesToRender, ps.Hooks, buildCache, nil, func(err error) error {
		log.Printf("warning: %v", err)
		return nil
	})

	needsRenderedMap := options.CaptureRenderedContent || (cfg.SSR != nil && !options.SkipSSR)
	var renderedContent map[string]string
	var formatContent map[string]map[string]string
	if needsRenderedMap {
		renderedContent = make(map[string]string, len(pagesToRender))
		for _, page := range pagesToRender {
			if len(page.RenderedBody) > 0 {
				renderedContent[renderedContentKey(page)] = page.HTML()
			}
		}
	}
	if options.CaptureRenderedContent {
		formatContent = make(map[string]map[string]string)
		for _, page := range pagesToRender {
			if len(page.FormatBodies) > 0 {
				key := renderedContentKey(page)
				formatContent[key] = make(map[string]string, len(page.FormatBodies))
				for format, body := range page.FormatBodies {
					formatContent[key][format] = string(body)
				}
			}
		}
	}

	// Phase 2: SSR for incremental rebuilds (preview mode)
	ssrSkipped := cfg.SSR == nil || options.SkipSSR
	ssrPagesRendered := 0

	if cfg.SSR != nil && !options.SkipSSR {
		contextOf := func(p *content.Page) *RenderContext {
			i := slices.IndexFunc(batches, func(b *siteBatch) bool { return slices.Contains(b.pages, p) })
			return batches[i].renderContext(siteContext)
		}
		// Collect pages needing SSR: rebuilt pages with custom elements.
		// Scan raw content (not rendered) since goldmark may strip raw HTML.
		contentPrefix := cfg.Structure.Content
		if contentPrefix == "" {
			contentPrefix = "content"
		}
		ssrHTML := make(map[string]string)
		for _, page := range pagesToRender {
			var rawContent string
			switch {
			case page.RelPath == "" && len(page.Content) == 0:
				// A generated taxonomy page has no source, so scan what its
				// layout rendered (issue #1320).
				rawContent = renderedContent[renderedContentKey(page)]
			case fsMode:
				rawContent = string(page.Content)
			default:
				rawContent = contentMap[filepath.ToSlash(filepath.Join(contentPrefix, page.RelPath))]
			}
			if tags := ssr.ScanComponents(rawContent); len(tags) > 0 {
				key := renderedContentKey(page)
				if html := renderedContent[key]; html != "" {
					ssrHTML[key] = html
				}
			}
		}

		// Also check for component definition changes — re-SSR pages
		// using changed components even if Phase 1 skipped them
		componentsDir := cfg.Structure.Components
		if componentsDir == "" {
			componentsDir = "components"
		}
		componentsDirPrefix := filepath.ToSlash(componentsDir) + "/"
		for _, f := range changedFiles {
			normalized := filepath.ToSlash(f)
			if strings.HasPrefix(normalized, componentsDirPrefix) {
				parts := strings.SplitN(strings.TrimPrefix(normalized, componentsDirPrefix), "/", 2)
				componentTag := parts[0]
				if fsMode {
					// Filesystem mode: scan all discovered pages for component usage
					for _, p := range allPages {
						pKey := renderedContentKey(p)
						if _, alreadyQueued := ssrHTML[pKey]; alreadyQueued {
							continue
						}
						if tags := ssr.ScanComponents(string(p.Content)); len(tags) > 0 {
							for _, tag := range tags {
								if tag == componentTag {
									if html := renderedContent[pKey]; html != "" {
										ssrHTML[pKey] = html
									} else {
										onDemand, renderErr := renderPages([]*content.Page{p}, contextOf(p), nil)
										if renderErr == nil && len(onDemand) > 0 && len(p.RenderedBody) > 0 {
											ssrHTML[pKey] = p.HTML()
										}
									}
									break
								}
							}
						}
					}
				} else {
					// Test mode: scan contentMap for component usage
					contentPrefix := cfg.Structure.Content
					if contentPrefix == "" {
						contentPrefix = "content"
					}
					for path, body := range contentMap {
						relPath := strings.TrimPrefix(path, contentPrefix+"/")
						if tags := ssr.ScanComponents(body); len(tags) > 0 {
							for _, tag := range tags {
								if tag == componentTag {
									for _, p := range allPages {
										if p.RelPath != relPath {
											continue
										}
										pKey := renderedContentKey(p)
										if _, alreadyQueued := ssrHTML[pKey]; alreadyQueued {
											continue
										}
										if html := renderedContent[pKey]; html != "" {
											ssrHTML[pKey] = html
										} else {
											onDemand, renderErr := renderPages([]*content.Page{p}, contextOf(p), nil)
											if renderErr == nil && len(onDemand) > 0 && len(p.RenderedBody) > 0 {
												ssrHTML[pKey] = p.HTML()
											}
										}
									}
									break
								}
							}
						}
					}
				}
			}
		}

		if len(ssrHTML) > 0 {
			ssrResult, err := BuildPhase2(ssrHTML, cfg.SSR)
			if err != nil {
				log.Printf("warning: incremental SSR failed: %v", err)
			} else {
				for _, page := range pagesToRender {
					if transformed, ok := ssrResult[renderedContentKey(page)]; ok {
						page.SetRenderedBody([]byte(transformed))
					}
				}
				for relPath, html := range ssrResult {
					renderedContent[relPath] = html
				}
				ssrPagesRendered = len(ssrResult)
			}
		}
	}

	if err := validateOutputDir(cfg); err != nil {
		return nil, err
	}
	outputDir := resolveDir(cfg.ProjectRoot, cfg.Build.Output)
	// Taken before writing, which releases the format bodies (issue #1347).
	var taxOutputs []string
	if taxonomiesRegenerated {
		taxOutputs = taxonomyOutputPaths(regeneratedTaxonomies)
	}
	// Taken before writing too: writing releases the pages (issue #1561).
	read := readLinks(cfg, pagesToRender)
	// Re-check output path claims (issue #1238). A conflict here is reported,
	// not fatal — the dev server surfaces it in the overlay and keeps serving,
	// per PLAN.md's dev-mode rules.
	claimEntries, claimOrigins, claimErr := incrementalClaims(cfg, allPages, incrementalPassthroughs)
	// Taxonomy pages claim their paths too, as in Build: a content page on a
	// term's URL is a conflict, whether or not this rebuild wrote the term.
	for _, batch := range batches {
		claimEntries = append(claimEntries, taxonomyClaims(cfg, batch.Taxonomies, batch.urlPrefix())...)
	}
	// So do the paths that plugins added in the last full build: a rebuild
	// doesn't run onBeforeValidation (issue #1561).
	claimEntries = append(claimEntries, buildCache.PluginOutputs()...)
	// Without the claims of every folder, there's no full list: alloy dev would
	// take a path that's missing for a free one (issue #1769).
	var pageClaims []validation.OutputPathEntry
	if claimErr != nil {
		claimEntries, pageClaims = nil, claimEntries
	}
	unwritten := unwrittenFormats(allPages, layoutsDir, permalinkCfg)
	// A full build empties the output folder first. So delete what was there for
	// a page that moved or is gone (issue #1824), and for a term that lost its
	// last page (issue #1347), unless something claims the path now. It's done
	// before writing, so a page can go to first.html/ after first.html.
	//
	// What is still claimed isn't known without this build's claims, or without
	// folder data, which holds permalinks. Then nothing is deleted. A stale path
	// that isn't deleted stays recorded, so a later rebuild retries it.
	removeStale := func(stale []string) []string {
		if claimErr != nil || loadFailed {
			return stale
		}
		// A page still claims a format that it's no longer written in, such as
		// after an edit to layout: false. That claim alone doesn't keep the file.
		claimants := make(map[string]int, len(claimEntries))
		for _, c := range claimEntries {
			claimants[c.Path]++
		}
		return RemoveStaleOutputs(outputDir, stale, slices.DeleteFunc(slices.Clone(claimEntries), func(c validation.OutputPathEntry) bool {
			return unwritten[c.Path] && claimants[c.Path] == 1
		}))
	}
	if fsMode {
		pageOutputs := pageOutputPaths(allPages, layoutsDir, permalinkCfg)
		if previousCache != nil {
			stale := staleOutputs(slices.Sorted(maps.Keys(previousCache.PageOutputs())), slices.Collect(maps.Keys(pageOutputs)))
			for _, p := range removeStale(stale) {
				pageOutputs[p] = ""
			}
		}
		buildCache.SetPageOutputs(pageOutputs)
	}
	if taxonomiesRegenerated {
		if previousCache != nil {
			stale := staleOutputs(previousCache.TaxonomyOutputs(), taxOutputs)
			taxOutputs = append(taxOutputs, removeStale(stale)...)
		}
		buildCache.SetTaxonomyOutputs(taxOutputs)
	}

	if err := writePages(outputDir, pagesToRender); err != nil {
		return nil, &OutputError{err}
	}

	// Populate cache hashes and template tracking for rendered pages. A
	// page discovered on disk gets its hash even when its file is empty, or
	// its old hash would stay and it would count as changed on every rebuild
	// (issue #1437). Virtual pages aren't discovered, so they get none.
	for _, page := range pagesToRender {
		_, discovered := frontMatterHashes[page.RelPath]
		if h, ok := prePageContentHash[page.RelPath]; ok {
			buildCache.SetHash(page.RelPath, h)
		} else if discovered || len(page.Content) > 0 {
			buildCache.SetHash(page.RelPath, cache.HashContent(page.Content))
		}
	}
	for pagePath, layoutPaths := range templateUsage {
		for _, layoutPath := range layoutPaths {
			buildCache.TrackTemplateUsage(pagePath, layoutPath)
		}
	}

	// Track virtual page RelPaths and dependencies in the cache so the
	// next incremental rebuild can do selective rendering (issues #970, #1058).
	// Clear stale tracking from the cloned previous cache first.
	buildCache.ClearVirtualPages()
	trackVirtualPages(buildCache, allPages, discoveredPaths)

	var capturedContent map[string]string
	if options.CaptureRenderedContent {
		capturedContent = renderedContent
	}

	var claimConflicts []error
	if claimErr != nil {
		claimConflicts = append(claimConflicts, claimErr)
	} else {
		conflicts, _ := validation.DetectConflicts(claimEntries)
		if len(conflicts) > 0 {
			claimConflicts = append(claimConflicts, formatConflicts(conflicts))
		}
		buildCache.SetConflictPages(conflictPages(allPages, conflicts))
	}

	// The page manifest lists the whole site, not only the pages this
	// rebuild rendered: allPages holds every page, so a deleted page leaves
	// it and an unchanged one stays (issue #1557). So do the links: a deleted
	// page breaks them on pages this rebuild didn't render (issue #1561).
	var manifest []manifestPage
	var broken []builderr.Warning
	if fsMode {
		manifest = manifestPages(cfg, allPages, langCodes, layoutsDir, permalinkCfg)
		if ps.Engine != nil {
			for _, batch := range batches {
				taxPages := taxonomyManifestPages(cfg, batch.Taxonomies, batch.lang, layoutsDir)
				manifest = append(manifest, writtenPages(taxPages, buildCache.TaxonomyOutputs())...)
			}
		}
		previous, _, _ := buildCache.Links()
		linked := linkedPages(manifest, read, previous)
		addLinkedFrom(manifest, linked)
		buildCache.SetLinks(linked, drafts, unwritten)
		if claimErr == nil { // or the site's output paths aren't known
			broken = CheckLinks(cfg, buildCache, claimEntries)
		}
	}

	var errs []error
	if ps.dataErr != nil {
		errs = append(errs, ps.dataErr)
	}
	errs = append(errs, claimConflicts...)
	for i := range errs {
		errs[i] = HideHeaderValues(cfg, errs[i])
	}

	result := &BuildResult{
		OutputDir:        cfg.Build.Output,
		PageCount:        len(pagesToRender),
		PagesSkipped:     skipped,
		SSRPagesRendered: ssrPagesRendered,
		Duration:         time.Since(start),
		SSRSkipped:       ssrSkipped,
		PagesRendered:    rendered,
		RenderedContent:  capturedContent,
		FormatContent:    formatContent,
		Cache:            buildCache,
		SiteData:         templateData,
		OutputClaims:     claimEntries,
		PageClaims:       pageClaims,
		CopyOrigins:      claimOrigins,
		Errors:           errs,
		BrokenLinks:      broken,
	}

	reportSummary(reporter, result.PageCount, result.Duration, result.PagesSkipped)

	// A rebuild with a claim conflict keeps the last good manifest.
	if fsMode && len(claimConflicts) == 0 {
		writePageManifest(cfg, manifest)
	}

	if ps.Hooks != nil && ps.Hooks.HasHooks(plugin.OnBuildComplete) {
		if _, hookErr := ps.Hooks.RunWithTimeout(plugin.OnBuildComplete, buildCompletePayload(result)); hookErr != nil {
			log.Printf("warning: plugin hook onBuildComplete: %v", hookErr)
		}
	}
	if ps.Hooks != nil {
		for _, w := range ps.Hooks.Warnings() {
			log.Printf("warning: %s", w)
		}
	}
	LogBrokenLinks(broken)

	if cascadeRecovered {
		ps.cascadeLoadFailed = false
	}
	return result, nil
}

// incrementalClaims recomputes the full output path claim set for an
// incremental rebuild — pages, their alternate formats and aliases, plus every
// copy source. BuildIncremental copies none of the copy sources itself (the dev
// watcher does), so the claim set it hands back has to describe the whole
// output directory for the watcher's own checks to stay accurate. With an error,
// it returns the claims of the pages alone.
func incrementalClaims(cfg *config.Config, pages []*content.Page, contentPassthroughs []static.PlannedCopy) ([]validation.OutputPathEntry, map[string]string, error) {
	contentDir := resolveDir(cfg.ProjectRoot, cfg.Structure.Content)
	contentLabel := validation.SourceDirLabel(cfg.ProjectRoot, contentDir)
	pageSource := func(page *content.Page, suffix string) string {
		label := page.RelPath
		if contentLabel != "" {
			label = contentLabel + "/" + filepath.ToSlash(page.RelPath)
		}
		return label + suffix
	}

	var entries []validation.OutputPathEntry
	for _, page := range pages {
		for _, c := range pageClaims(page) {
			entries = append(entries, validation.OutputPathEntry{Path: c.Path, Source: pageSource(page, c.Source)})
		}
	}

	if cfg.Sitemap.Enabled && len(pages) > 0 {
		entries = append(entries, validation.OutputPathEntry{
			Path: "sitemap.xml", Source: "sitemap.xml (generated)",
		})
	}

	copyClaims, err := validation.CollectCopyClaims(validation.CopySources{
		ProjectRoot:         cfg.ProjectRoot,
		StaticDir:           resolveDir(cfg.ProjectRoot, cfg.Structure.Static),
		AssetsDir:           resolveDir(cfg.ProjectRoot, cfg.Structure.Assets),
		ContentDir:          contentDir,
		Passthrough:         cfg.Passthrough,
		ManagedDirs:         static.ManagedDirs(cfg),
		ContentPassthroughs: contentPassthroughs,
	})
	if err != nil {
		return entries, nil, fmt.Errorf("collecting output paths: %w", err)
	}
	origins := make(map[string]string, len(copyClaims))
	for _, c := range copyClaims {
		entries = append(entries, c.Entry())
		origins[c.Path] = c.Origin
	}
	return entries, origins, nil
}

// pageClaims returns the output paths that a page claims: its own, its other
// formats' and its aliases'. Source has only what comes after the page's name.
func pageClaims(page *content.Page) []validation.OutputPathEntry {
	if !output.ShouldWrite(page.URL) {
		return nil
	}
	outPath := output.ComputeOutputPath(page.URL)
	claims := []validation.OutputPathEntry{{Path: outPath}}
	for _, format := range page.Outputs {
		if format == "html" {
			continue
		}
		claims = append(claims, validation.OutputPathEntry{
			Path: formatOutputPath(outPath, format), Source: " (" + format + ")",
		})
	}
	aliases, _ := permalink.ResolveAliases(page)
	for _, alias := range aliases {
		claims = append(claims, validation.OutputPathEntry{
			Path: output.ComputeOutputPath(alias), Source: " (alias)",
		})
	}
	return claims
}

// OutputError is an error that BuildIncremental met while it wrote pages. Files
// are deleted by then, and some pages are written, so the previous cache doesn't
// describe the output any more: the next rebuild has to be a full one.
type OutputError struct{ Err error }

func (e *OutputError) Error() string { return e.Err.Error() }
func (e *OutputError) Unwrap() error { return e.Err }

// writePages writes each page to outputDir, with its formats and aliases.
func writePages(outputDir string, pages []*content.Page) error {
	dirCache := output.NewDirectoryCache()
	for _, page := range pages {
		if !output.ShouldWrite(page.URL) {
			page.ReleaseRenderedBody()
			continue
		}
		outPath := output.ComputeOutputPath(page.URL)
		if err := output.WriteFileCached(outputDir, outPath, page.RenderedBody, dirCache); err != nil {
			return fmt.Errorf("writing output %s: %w", outPath, err)
		}
		for format, fmtBody := range page.FormatBodies {
			fmtPath := formatOutputPath(outPath, format)
			if err := output.WriteFileCached(outputDir, fmtPath, fmtBody, dirCache); err != nil {
				return fmt.Errorf("writing %s output %s: %w", format, fmtPath, err)
			}
		}
		aliases, aliasErr := permalink.ResolveAliases(page)
		if aliasErr != nil {
			return fmt.Errorf("resolving aliases for %s: %w", page.RelPath, aliasErr)
		}
		if len(aliases) > 0 {
			if err := output.WriteAliasesCached(outputDir, aliases, page.RenderedBody, dirCache); err != nil {
				return fmt.Errorf("writing aliases for %s: %w", page.RelPath, err)
			}
		}
		page.ReleaseRenderedBody()
	}
	return nil
}

// pageOutputPaths returns the output paths that a build writes for pages, each
// with the source path of its page. A page also claims formats that it isn't
// written in, and a file at such a path isn't Alloy's.
func pageOutputPaths(pages []*content.Page, layoutsDir string, permalinkCfg map[string]string) map[string]string {
	paths := make(map[string]string, len(pages))
	for _, page := range pages {
		formats, written := otherFormats(page, layoutsDir, permalinkCfg)
		for _, c := range pageClaims(page) {
			if written || !slices.Contains(formats, c.Path) {
				paths[c.Path] = page.RelPath
			}
		}
	}
	return paths
}

// conflictPages returns the source paths of the pages that claim a path in
// conflicts (issue #1758).
func conflictPages(pages []*content.Page, conflicts []validation.Conflict) map[string]bool {
	if len(conflicts) == 0 {
		return nil
	}
	paths := make(map[string]bool, len(conflicts))
	for _, c := range conflicts {
		paths[c.Path] = true
	}
	named := make(map[string]bool)
	for _, page := range pages {
		for _, c := range pageClaims(page) {
			if paths[c.Path] {
				named[page.RelPath] = true
			}
		}
	}
	return named
}

// AfterFullBuild brings a reused PipelineState in line with a full Build
// that succeeded (issue #1306). That Build rendered every page, so a
// recovery still pending from an earlier failed incremental reload is no
// longer needed; the state reloads the folder data and keeps a recovery
// pending only if it doesn't load. Whether the Build itself rendered pages
// without folder data travels in its cache (issue #1324), so a file fixed
// while the Build ran still counts as broken. alloy dev calls it after each
// full rebuild, which builds with its own state.
func (ps *PipelineState) AfterFullBuild(cfg *config.Config) {
	ps.cascadeLoadFailed = !reloadCascadeData(cfg, ps)
}

// reloadCascadeData reads every _data.yaml in the content directory again,
// the same way InitPipelineState does, so a rebuild renders with the folder
// data on disk instead of the copy read at startup (issue #1306). A read
// error is a warning and leaves no folder data, as in a fresh build. It
// reports whether the cascade loaded.
func reloadCascadeData(cfg *config.Config, ps *PipelineState) bool {
	contentDir := resolveDir(cfg.ProjectRoot, cfg.Structure.Content)
	cascadeData, err := cascade.LoadDirectoryCascade(contentDir)
	if err != nil {
		log.Printf("warning: loading cascade data: %v", err)
	}
	ps.CascadeData = cascadeData
	return err == nil
}

// changedCascadeDirs returns the folders, relative to the content directory
// in slash form, of every _data.yaml or _data.yml in changedFiles. The root
// of the content directory is ".". A deleted file is a changed path too.
// Paths are matched against structure.content, so a content directory with
// any name works (issue #1306).
func changedCascadeDirs(cfg *config.Config, changedFiles []string) []string {
	contentDir := filepath.Clean(resolveDir(cfg.ProjectRoot, cfg.Structure.Content))
	var dirs []string
	for _, f := range changedFiles {
		path := filepath.FromSlash(f)
		if name := filepath.Base(path); name != "_data.yaml" && name != "_data.yml" {
			continue
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(cfg.ProjectRoot, path)
		}
		rel, err := filepath.Rel(contentDir, filepath.Dir(path))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		dirs = append(dirs, filepath.ToSlash(rel))
	}
	return dirs
}

// addPagesUnderDirs appends to pagesToRender every page in allPages that sits
// in one of dirs or below it, unless it is already queued. It returns the new
// list and how many pages it added.
func addPagesUnderDirs(pagesToRender, allPages []*content.Page, dirs []string) ([]*content.Page, int) {
	if len(dirs) == 0 {
		return pagesToRender, 0
	}
	queued := make(map[*content.Page]bool, len(pagesToRender))
	for _, p := range pagesToRender {
		queued[p] = true
	}
	added := 0
	for _, page := range allPages {
		if queued[page] {
			continue
		}
		if isUnderDirs(page, dirs) {
			pagesToRender = append(pagesToRender, page)
			queued[page] = true
			added++
		}
	}
	return pagesToRender, added
}

// isUnderDirs reports whether page sits in one of dirs or below it.
func isUnderDirs(page *content.Page, dirs []string) bool {
	rel := filepath.ToSlash(page.RelPath)
	return slices.ContainsFunc(dirs, func(dir string) bool {
		return dir == "." || strings.HasPrefix(rel, dir+"/")
	})
}

// frontMatterHash hashes a discovered page's front matter block: the source
// bytes before its body (issue #1320). It reads the source, not the parsed
// map, and runs before pagination, which changes a paginated source page.
func frontMatterHash(page *content.Page) string {
	raw := page.Content
	if len(page.Body) <= len(raw) && bytes.HasSuffix(raw, page.Body) {
		raw = raw[:len(raw)-len(page.Body)]
	}
	return cache.HashContent(raw)
}

// changedFrontMatter returns the source path of each page whose front matter
// differs from the previous build, or that has no recorded hash (it is new, or
// the cache predates front matter hashes), or that had one and is gone.
func changedFrontMatter(previous *cache.Cache, current map[string]string) []string {
	var changed []string
	for relPath, h := range current {
		prev, ok := previous.FrontMatterHash(relPath)
		if !ok || prev != h {
			changed = append(changed, relPath)
		}
	}
	for _, relPath := range previous.FrontMatterHashPaths() {
		if _, ok := current[relPath]; !ok {
			changed = append(changed, relPath)
		}
	}
	return changed
}

// hasContentHooks reports whether hooks has an onContentLoaded or
// onDataCascadeReady hook, which can set a page field from its body
// (issue #1437).
func hasContentHooks(hooks *plugin.HookRegistry) bool {
	return hooks != nil &&
		(hooks.HasHooks(plugin.OnContentLoaded) || hooks.HasHooks(plugin.OnDataCascadeReady))
}

// contentChanged reports whether any page's file differs from the previous
// build, or has no recorded hash (issue #1437).
func contentChanged(previous *cache.Cache, pages []*content.Page) bool {
	for _, page := range pages {
		if !previous.ShouldSkipFile(page.RelPath, page.Content) {
			return true
		}
	}
	return false
}

// staleOutputs returns the output paths of the previous build that aren't in
// current, those of this rebuild.
func staleOutputs(previous, current []string) []string {
	kept := make(map[string]bool, len(current))
	for _, p := range current {
		kept[p] = true
	}
	var stale []string
	for _, p := range previous {
		if !kept[p] {
			stale = append(stale, p)
		}
	}
	return stale
}

// RemoveStaleOutputs deletes each stale output path, and each folder that this
// leaves empty (issues #1347, #1824). A path that something claims now is left
// alone and forgotten: it's that claim's output. docs//a.html and docs/a.html
// are one path. It returns the paths it couldn't delete, to retry on a later
// rebuild.
func RemoveStaleOutputs(outputDir string, stale []string, claims []validation.OutputPathEntry) []string {
	if len(stale) == 0 {
		return nil
	}
	claimed := make(map[string]bool, len(claims))
	anyCase := make(map[string]string, len(claims))
	for _, c := range claims {
		claimPath := path.Clean(c.Path)
		claimed[claimPath] = true
		anyCase[strings.ToLower(claimPath)] = claimPath
	}
	var pending []string
	for _, rel := range stale {
		rel = path.Clean(rel)
		if claimed[rel] {
			continue
		}
		// On a disk that ignores case, /About/ and /about/ are one file.
		if other, ok := anyCase[strings.ToLower(rel)]; ok && sameFile(outputDir, rel, other) {
			continue
		}
		if err := os.Remove(filepath.Join(outputDir, filepath.FromSlash(rel))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("warning: removing %s, which isn't part of the site any more: %v", rel, err)
			pending = append(pending, rel)
			continue
		}
		for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
			if os.Remove(filepath.Join(outputDir, filepath.FromSlash(dir))) != nil {
				break // it has other files
			}
		}
	}
	return pending
}

// sameFile reports whether the output paths a and b are one file on the disk.
func sameFile(outputDir, a, b string) bool {
	infoA, errA := os.Stat(filepath.Join(outputDir, filepath.FromSlash(a)))
	infoB, errB := os.Stat(filepath.Join(outputDir, filepath.FromSlash(b)))
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// pagesNotIn returns the pages of all that aren't in some, in order.
func pagesNotIn(all, some []*content.Page) []*content.Page {
	skip := make(map[*content.Page]bool, len(some))
	for _, p := range some {
		skip[p] = true
	}
	var rest []*content.Page
	for _, p := range all {
		if !skip[p] {
			rest = append(rest, p)
		}
	}
	return rest
}
