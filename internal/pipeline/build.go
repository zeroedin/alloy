package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yuin/goldmark"

	"github.com/zeroedin/alloy/internal/assets"
	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/cache"
	"github.com/zeroedin/alloy/internal/cascade"
	"github.com/zeroedin/alloy/internal/collection"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/fetch"
	"github.com/zeroedin/alloy/internal/fileutil"
	"github.com/zeroedin/alloy/internal/i18n"
	"github.com/zeroedin/alloy/internal/ordered"
	"github.com/zeroedin/alloy/internal/output"
	"github.com/zeroedin/alloy/internal/permalink"
	"github.com/zeroedin/alloy/internal/plugin"
	"github.com/zeroedin/alloy/internal/sitetime"
	"github.com/zeroedin/alloy/internal/static"
	tmpl "github.com/zeroedin/alloy/internal/template"
	"github.com/zeroedin/alloy/internal/validation"
)

func reportStartStage(r ProgressReporter, name string, total int) {
	if r != nil {
		r.StartStage(name, total)
	}
}
func reportMessage(r ProgressReporter, text string) {
	if r != nil {
		r.Message(text)
	}
}
func reportUpdate(r ProgressReporter, current int, filePath string, elapsed time.Duration) {
	if r != nil {
		r.Update(current, filePath, elapsed)
	}
}
func reportEndStage(r ProgressReporter) {
	if r != nil {
		r.EndStage()
	}
}
func reportSummary(r ProgressReporter, pageCount int, duration time.Duration, pagesSkipped int) {
	if r != nil {
		r.Summary(pageCount, duration, pagesSkipped)
	}
}

// BuildOptions controls optional pipeline behavior.
type BuildOptions struct {
	SkipSSR                bool             // true = skip Phase 2 entirely, regardless of cfg.SSR
	CaptureRenderedContent bool             // true = populate BuildResult.RenderedContent (test-only; default false halves peak memory)
	PipelineState          *PipelineState   // pre-built state to reuse (BuildIncremental only)
	Profile                bool             // true = record per-stage timing in BuildResult.StageTimings
	Reporter               ProgressReporter // progress output; nil = silent
}

// BuildResult holds the outcome of a build.
type BuildResult struct {
	OutputDir           string
	PageCount           int
	PagesSkipped        int // pages skipped via cache (incremental only)
	SSRPagesRendered    int // pages that went through Phase 2 SSR
	Duration            time.Duration
	Errors              []error
	SSRSkipped          bool                         // true when Phase 2 was skipped (no ssr: config or SkipSSR)
	PagesRendered       []string                     // source paths of pages that were rendered
	RenderedContent     map[string]string            // page key → final rendered HTML (RelPath for regular pages, URL for generated pages)
	FormatContent       map[string]map[string]string // page key → format → rendered content (non-HTML format bodies, issue #1102)
	ContentPassthroughs []string                     // output paths of non-content files copied from content/
	StageTimings        []StageTiming                // per-stage durations (populated when BuildOptions.Profile is true)
	Cache               *cache.Cache                 // in-memory cache with content hashes for incremental rebuild (issue #639)
	SiteData            map[string]interface{}       // enriched site data (data files + external sources + hooks)
	// SourceData holds each source's value by its site.data key, as fetched,
	// before onDataFetched. alloy dev puts these back after a data file
	// edit, which reloads only the data files (issue #1402).
	SourceData map[string]interface{}

	// OutputClaims is every output path this build claimed, with the source
	// that claimed it. The dev server keeps it so a watcher recopy can check a
	// destination before writing (issue #1238) — BuildIncremental copies none
	// of the static, asset, or passthrough sources, the watcher does.
	OutputClaims []validation.OutputPathEntry

	// CopyOrigins maps each copied output path to the project-relative source
	// file that produces it, so a watcher can tell a path it already owns from
	// one another source claims.
	CopyOrigins map[string]string

	// BrokenLinks holds the links in the pages that go nowhere (issue #1561).
	BrokenLinks []builderr.Warning
}

func buildCompletePayload(r *BuildResult) *plugin.HookBuildCompletePayload {
	errs := make([]string, 0, len(r.Errors))
	for _, e := range r.Errors {
		if e != nil {
			errs = append(errs, e.Error())
		}
	}
	return &plugin.HookBuildCompletePayload{
		PageCount: r.PageCount,
		Duration:  r.Duration.String(),
		Errors:    errs,
		OutputDir: r.OutputDir,
	}
}

// RenderContext bundles shared rendering state passed through the render call
// chain, reducing parameter counts on renderPages and related functions.
type RenderContext struct {
	Cfg            *config.Config
	SiteData       map[string]interface{}
	CollectionsCtx map[string]interface{}
	TaxonomiesCtx  map[string]interface{}
	LangContexts   []i18n.LanguageContext
	Pages          []*content.Page
	Engine         tmpl.TemplateEngine
	TemplateUsage  map[string][]string
	LayoutCache    map[string]tmpl.Template
	Goldmark       goldmark.Markdown
	PermalinkCfg   map[string]string
	Registry       *plugin.Registry
	// SitePages builds site.pages once for the renders of a pass, on first
	// read (issue #1360). Each pass gets a new one, so a page a hook changed
	// between passes is listed as it is now.
	SitePages *tmpl.SitePages
}

// Build runs the complete build pipeline (Phase 0 through Phase 3).
// Pass BuildOptions to control pipeline behavior (e.g., SkipSSR for dev mode).
// It writes .alloy/build-errors.json, whether or not the build passed.
func Build(cfg *config.Config, opts ...BuildOptions) (*BuildResult, error) {
	result, err := runBuild(cfg, opts...)
	if cfg.ProjectRoot != "" {
		WriteBuildErrors(cfg.ProjectRoot, brokenLinks(result, err), err)
	}
	return result, err
}

func runBuild(cfg *config.Config, opts ...BuildOptions) (*BuildResult, error) {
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

	// The site's time zone, for every date this build reads and shows
	// (issue #1553). It's set on every build, so a site without the key
	// gets UTC even after one with it.
	loc, err := cfg.TimezoneLocation()
	if err != nil {
		return nil, fmt.Errorf("validation error: %w", err)
	}
	if cfg.Timezone == "" {
		loc = nil
	}
	sitetime.Set(loc)
	// Every build and rebuild filters pages against the same time, and
	// templates see it as "now" (issue #1554).
	sitetime.SetNow(cfg.Datetime)

	// Intentional mutation: downstream code (resolveDir, layout resolution,
	// output writing, cache persistence) reads cfg.ProjectRoot pervasively.
	// Threading a local variable would require changing dozens of call sites.
	if cfg.ProjectRoot == "" {
		if wd, err := os.Getwd(); err == nil {
			cfg.ProjectRoot = wd
		}
	}

	var timer *StageTimer
	if options.Profile {
		timer = &StageTimer{}
	}

	// Validate output directory doesn't overlap with managed directories.
	// Must run before any filesystem operations (clean, static copy) to
	// prevent destructive actions on managed dirs like content/ (issue #492).
	if err := validateOutputDir(cfg); err != nil {
		return nil, err
	}

	// Track which pages use which layouts for cache invalidation
	templateUsage := make(map[string][]string) // page.RelPath → layoutPaths (relative)

	// Plugin system: discover plugins and set up hook registry
	timer.Start("Plugin discovery")
	registry, hooks, pluginWarnings := DiscoverPlugins(cfg)
	for _, w := range pluginWarnings {
		log.Printf("warning: %s", w)
	}
	for _, w := range registry.ConflictWarnings() {
		log.Printf("warning: %s", w)
	}

	// Deferred cleanup — declared before onConfig so it runs on all exit
	// paths, including onConfig errors. registry.Close() shuts down all
	// runtimes (primary bridges + worker pools).
	var workerPoolReady chan struct{}
	defer func() {
		if workerPoolReady != nil {
			<-workerPoolReady
		}
		registry.Close()
	}()

	// A plugin that fails to load fails the build, naming the file and why
	// (issue #1468). A file in plugins/ that isn't a plugin was only a warning.
	if errs := registry.LoadErrors(); len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	// Fire onConfig hook — plugins can mutate config via the mutable allowlist
	// (see PLAN.md §onConfig mutation semantics). Must run before output dir
	// resolution and worker pool spawn.
	//
	// The hooks start from the site's own config, not from what they made of
	// it in the last build (issue #1640). It's put back only now: when a
	// plugin fails to load, the output is still the last build's, and so is
	// the config that alloy dev copies files with.
	cfg.RestoreOriginal()
	hooks.SetTimeout(cfg.Plugins.Timeout)
	if hooks.HasHooks(plugin.OnConfig) {
		cfg.KeepOriginal()
		result, err := hooks.RunWithTimeout(plugin.OnConfig, cfg)
		if err != nil {
			return nil, fmt.Errorf("plugin hook onConfig: %w", err)
		}
		if err := applyOnConfigResult(cfg, result); err != nil {
			return nil, hookError(plugin.OnConfig, fmt.Errorf("plugin hook onConfig: %w", err))
		}
		hooks.SetTimeout(cfg.Plugins.Timeout)
	}

	// Spawn worker pools asynchronously so bridge startup overlaps with pipeline init.
	if hooks.HasHooks(plugin.OnPageRendered) {
		workerPoolReady = make(chan struct{})
		go func() {
			defer close(workerPoolReady)
			numWorkers := plugin.ResolveWorkerCount(cfg.Plugins.Workers)
			for _, rt := range registry.Runtimes() {
				if wp, ok := rt.(interface {
					PrepareWorkerPool(int) error
				}); ok {
					if err := wp.PrepareWorkerPool(numWorkers); err != nil {
						log.Printf("warning: worker pool setup: %v", err)
					}
				}
			}
		}()
	}

	// Re-validate output dir after hooks in case a plugin changed Build.Output.
	if err := validateOutputDir(cfg); err != nil {
		return nil, err
	}

	// Resolved here because later validation stages need the path; the
	// directory itself is not cleaned or created until validation has passed
	// (issue #1255).
	outputDir := resolveDir(cfg.ProjectRoot, cfg.Build.Output)

	staticDir := resolveDir(cfg.ProjectRoot, cfg.Structure.Static)
	assetsDir := resolveDir(cfg.ProjectRoot, cfg.Structure.Assets)

	// Stage 1: engine + plugins + cascade + site data
	timer.Start("Pipeline init (engine+data)")
	ps, err := InitPipelineState(cfg, registry, hooks)
	if err != nil {
		return nil, err
	}
	engine := ps.Engine
	siteData := ps.SiteData
	permalinkCfg := buildPermalinkCfg(ps)

	// ═══ Content pipeline ═══

	contentDir := ps.ContentDir
	layoutsDir := resolveDir(cfg.ProjectRoot, cfg.Structure.Layouts)

	// The keys that come from data files. A source that sets one of them
	// replaces that file's data, and counts as a source (issue #1396).
	dataFileKeys := make(map[string]bool, len(ps.dataFileKeys))
	for k := range ps.dataFileKeys {
		dataFileKeys[k] = true
	}

	// Each source's value as fetched, before onDataFetched (issue #1402).
	sourceData := make(map[string]interface{}, len(cfg.Sources))

	// Fetch external data sources and merge into siteData
	timer.Start("External sources")
	if len(cfg.Sources) > 0 {
		if siteData == nil {
			siteData = make(map[string]interface{})
		}
		cacheDir := resolveDir(cfg.ProjectRoot, ".alloy/fetch-cache")
		headers, err := expandSourceHeaders(cfg)
		if err != nil {
			return nil, err
		}
		for name, src := range cfg.Sources {
			if headers[name].missing {
				continue // alloy dev: no data, and the warning is logged
			}
			var fetched interface{}
			var fetchErr error
			switch src.Type {
			case "rest", "graphql":
				entry := sourceCacheEntry(src)
				if src.Cache > 0 && !cfg.Refetch {
					if cached, found := fetch.GetCached(entry, cacheDir, src.Cache); found {
						fetched = cached
						break
					}
				}
				if src.Type == "rest" {
					fetched, fetchErr = fetch.FetchREST(src.URL, headers[name].headers...)
				} else {
					fetched, fetchErr = fetch.FetchGraphQL(src.Endpoint, src.Query, headers[name].headers...)
				}
				fetchErr = fetch.Redact(fetchErr, headers[name].variables)
				if fetchErr == nil && src.Cache > 0 {
					if variable := fetch.FindVariable(fetched, headers[name].variables); variable != "" {
						log.Printf("warning: source %q isn't cached: its reply has the value of %s", name, variable)
						break
					}
					if cacheErr := fetch.SaveCache(entry, cacheDir, fetched); cacheErr != nil {
						log.Printf("warning: caching source %s: %v", name, cacheErr)
					}
				}
			case "plugin":
				if !cfg.Refetch && src.Cache > 0 {
					if cached, found := fetch.GetCachedPluginSource(src.Plugin, cacheDir, src.Cache); found {
						fetched = cached
						break
					}
				}
				configMap := map[string]interface{}{
					"type":   src.Type,
					"plugin": src.Plugin,
					"cache":  src.Cache,
					"as":     src.As,
				}
				fetched, fetchErr = fetch.FetchPluginSource(src.Plugin, configMap)
				if fetchErr == nil {
					if cacheErr := fetch.SaveCache(src.Plugin, cacheDir, fetched); cacheErr != nil {
						log.Printf("warning: caching plugin source %s: %v", src.Plugin, cacheErr)
					}
				}
			default:
				return nil, fmt.Errorf("source %q: unknown type %q: use rest, graphql or plugin", name, src.Type)
			}
			if fetchErr != nil {
				if src.Type == "plugin" {
					return nil, fmt.Errorf("source %q (plugin %q): %w", name, src.Plugin, fetchErr)
				}
				// A page that reads the source would render with nothing
				// there, so the build stops (issue #1576).
				return nil, fmt.Errorf("source %q: %w", name, fetchErr)
			}
			key := src.As
			if key == "" {
				key = name
			}
			if _, exists := siteData[key]; exists {
				log.Printf("warning: source %q overwrites existing data key %q", name, key)
			}
			siteData[key] = fetched
			sourceData[key] = fetched
			delete(dataFileKeys, key)
		}
	}

	if siteData == nil {
		siteData = make(map[string]interface{})
	}
	dataResult, err := ps.Hooks.RunWithTimeout(plugin.OnDataFetched, siteData)
	if err != nil {
		return nil, fmt.Errorf("plugin hook onDataFetched: %w", err)
	}
	switch modified := dataResult.(type) {
	case map[string]interface{}:
		for k, v := range modified {
			siteData[k] = v
		}
	case *ordered.Map:
		for _, entry := range modified.Entries() {
			siteData[entry.Key] = entry.Value
		}
	}
	if ps.Hooks.HasHooks(plugin.OnDataFetched) {
		markDataOrigins(siteData, dataFileKeys)
	}

	// Keep PipelineState in sync after sources merge may have replaced the map
	ps.SiteData = siteData
	ps.SourceData = sourceData

	// Inject site data into plugin runtimes so alloy.data is available
	// during template filter/shortcode calls and post-discovery hooks (issue #339).
	timer.Start("Plugin data injection")
	for _, rt := range registry.Runtimes() {
		if err := rt.SetSiteData(siteData); err != nil {
			log.Printf("warning: setting site data for plugin: %v", err)
		}
	}

	// ═══ Unified two-pass pipeline (issue #280) ═══
	// Always operates on language batches. Single-language sites produce one batch.
	// Pass 1 (steps 3-11): discover + content-render per batch.
	// LinkTranslations between passes (no-op for single batch).
	// Pass 2 (steps 12-15): layout resolution + rendering per batch.

	langContexts, err := siteLanguages(cfg, contentDir)
	if err != nil {
		return nil, err
	}
	langCodes := languageCodes(langContexts)
	multiLang := langContexts != nil
	if !multiLang {
		langContexts = []i18n.LanguageContext{{Code: cfg.Language, Root: true}}
	}

	type langBatch struct {
		ctx           i18n.LanguageContext
		pages         []*content.Page
		collections   map[string]interface{}
		taxonomies    map[string]*collection.TaxonomyCollection
		taxonomiesCtx map[string]interface{}
		listMaps      []listMap
		paged         []pagedItems
	}
	var batches []langBatch
	var pages []*content.Page
	var rendered []string
	var contentPassthroughs []static.PlannedCopy

	// ── Pass 1a: discover + prepare per batch (steps 3-9) ──
	timer.Start("Pass 1a: discovery+collections")
	reportStartStage(reporter, "Discovering", -1)
	// Track filesystem-discovered page RelPaths so virtual pages injected
	// by onPagesReady can be identified and recorded in the build cache
	// for BuildIncremental parity (issue #970).
	discoveredPaths := make(map[string]bool)
	// Front matter hashes of every discovered page, taken from the source
	// before lifecycle filtering and pagination (issue #1320).
	frontMatterHashes := make(map[string]string)
	// The output paths of the drafts this build leaves out (issue #1561).
	drafts := make(map[string]bool)
	for _, lc := range langContexts {
		// Content directory: content/<lang>/ for multi-language, content/ for single
		batchContentDir := contentDir
		if multiLang {
			batchContentDir = filepath.Join(contentDir, lc.Code)
		}

		batchPages, batchPassthroughs, err := content.DiscoverWithPassthrough(batchContentDir, cfg.Content.Formats)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("content discovery (%s): %w", lc.Code, err)
		}
		contentPassthroughs = append(contentPassthroughs,
			planContentFiles(batchContentDir, i18n.OutputPrefix(lc.Code, lc.Root), batchPassthroughs)...)

		// Set lang + prefix RelPath for multi-language translation linking.
		// Single-language builds skip this to avoid injecting i18n context
		// (site.language, lang front matter) that wasn't present before.
		if multiLang {
			for _, page := range batchPages {
				page.FrontMatter["lang"] = lc.Code
				page.RelPath = lc.Code + "/" + page.RelPath
			}
		}

		for _, page := range batchPages {
			frontMatterHashes[page.RelPath] = frontMatterHash(page)
		}

		plRenderer := newPermalinkRenderer(engine)

		// Permalink resolution — uses per-page cascade data so nested
		// _data.yaml permalink patterns are respected (issue #910).
		prefix := i18n.OutputPrefix(lc.Code, lc.Root)
		langPrefix := lc.Code + "/"
		pageURL := func(page *content.Page) (string, error) {
			if !multiLang {
				return resolvePagePermalink(page, ps, plRenderer)
			}
			// Strip lang prefix from RelPath so permalink resolver
			// doesn't double it (e.g., /es/es/about/). The cascade
			// lookup must use the original (un-stripped) RelPath so
			// language-specific _data.yaml entries are found (issue #914).
			origRelPath := page.RelPath
			page.RelPath = strings.TrimPrefix(page.RelPath, langPrefix)
			url, err := resolvePagePermalink(page, ps, plRenderer, origRelPath)
			page.RelPath = origRelPath
			return withLanguagePrefix(url, prefix), err
		}

		// Lifecycle filter
		if !cfg.IncludeDrafts {
			maps.Copy(drafts, draftOutputs(batchPages, ps, layoutsDir, permalinkCfg, pageURL))
		}
		batchPages = content.FilterByLifecycle(batchPages, sitetime.Now(), cfg.IncludeDrafts)

		for _, page := range batchPages {
			url, err := pageURL(page)
			if err != nil {
				return nil, permalinkError(page, fmt.Errorf("permalink resolution: %s: %w", page.RelPath, err))
			}
			page.URL = url
		}

		// Snapshot discovered pages before onPagesReady can inject virtual pages (issue #970).
		for _, p := range batchPages {
			discoveredPaths[p.RelPath] = true
		}

		// Cascade + onPagesReady + collections + taxonomies
		var bc *batchContext
		batchPages, bc, err = applyBatchContext(batchPages, cfg, ps, permalinkCfg)
		if err != nil {
			return nil, err
		}

		// Pagination
		batchPages, err = processPagination(batchPages, cfg, siteData, bc.Collections, engine, prefix)
		if err != nil {
			return nil, err
		}

		pages = append(pages, batchPages...)
		batches = append(batches, langBatch{
			ctx:           lc,
			pages:         batchPages,
			collections:   bc.Collections,
			taxonomies:    bc.Taxonomies,
			taxonomiesCtx: bc.TaxonomiesCtx,
			listMaps:      bc.listMaps,
			paged:         collectionPagination(batchPages),
		})
	}
	reportEndStage(reporter)

	// Pre-build validation: permalink/alias conflicts.
	// Runs after onPagesReady (permalinks, aliases, and output formats are final)
	// but before content rendering so conflicts fail fast without wasted work.
	timer.Start("Validation")
	if aliasErrs := validation.ValidatePermalinkAliases(pages); len(aliasErrs) > 0 {
		return nil, aliasErrs[0]
	}
	var outputEntries []validation.OutputPathEntry
	// Page sources are labelled with the content directory prefix so a
	// conflict names "content/about.md" rather than a bare "about.md" that
	// reads ambiguously beside a copied file's path (issue #1238).
	contentLabel := validation.SourceDirLabel(cfg.ProjectRoot, contentDir)
	pageSource := func(page *content.Page, suffix string) string {
		label := page.RelPath
		if contentLabel != "" {
			label = contentLabel + "/" + filepath.ToSlash(page.RelPath)
		}
		return label + suffix
	}
	for _, page := range pages {
		if !output.ShouldWrite(page.URL) {
			continue
		}
		outPath := output.ComputeOutputPath(page.URL)
		outputEntries = append(outputEntries, validation.OutputPathEntry{
			Path: outPath, Source: pageSource(page, ""),
		})
		for _, format := range page.Outputs {
			if format == "html" {
				continue
			}
			fmtPath := formatOutputPath(outPath, format)
			outputEntries = append(outputEntries, validation.OutputPathEntry{
				Path: fmtPath, Source: pageSource(page, " ("+format+")"),
			})
		}
		aliases, _ := permalink.ResolveAliases(page)
		for _, alias := range aliases {
			aliasPath := output.ComputeOutputPath(alias)
			outputEntries = append(outputEntries, validation.OutputPathEntry{
				Path: aliasPath, Source: pageSource(page, " (alias)"),
			})
		}
	}
	for _, batch := range batches {
		urlPrefix := i18n.OutputPrefix(batch.ctx.Code, batch.ctx.Root)
		outputEntries = append(outputEntries, taxonomyClaims(cfg, batch.taxonomies, urlPrefix)...)
	}
	// Fire onBeforeValidation — plugins can register additional output paths
	// (e.g., _redirects for Netlify). Payload: { outputPaths: [...] }.
	// Return: { addOutputs: { "path": "source" } }. Added paths feed into
	// DetectConflicts(). Fires here — after output path computation, after
	// onPagesReady, after taxonomy collection and pagination (issue #975).
	var pluginOutputs []validation.OutputPathEntry
	if hooks.HasHooks(plugin.OnBeforeValidation) {
		outputPaths := make([]string, len(outputEntries))
		for i, e := range outputEntries {
			outputPaths[i] = e.Path
		}
		payload := map[string]interface{}{
			"outputPaths": outputPaths,
		}
		err := hooks.RunEachWithTimeout(plugin.OnBeforeValidation,
			func(_ int, _ *plugin.HookScope) interface{} { return payload },
			func(_ int, _ *plugin.HookScope, result interface{}) error {
				resultMap, ok := toGoMap(result)
				if !ok {
					return nil
				}
				for key := range resultMap {
					if key != "addOutputs" {
						return fmt.Errorf("onBeforeValidation returned unrecognized key %q — only \"addOutputs\" is recognized", key)
					}
				}
				addOutputsVal, hasAddOutputs := resultMap["addOutputs"]
				if !hasAddOutputs {
					return nil
				}
				addOutputsMap, ok := toGoMap(addOutputsVal)
				if !ok {
					return fmt.Errorf("onBeforeValidation addOutputs must be a map, got %T", addOutputsVal)
				}
				for path, source := range addOutputsMap {
					pluginOutputs = append(pluginOutputs, validation.OutputPathEntry{
						Path:   path,
						Source: fmt.Sprintf("%v", source),
					})
				}
				return nil
			},
		)
		if err != nil {
			return nil, fmt.Errorf("plugin hook onBeforeValidation: %w", err)
		}
		outputEntries = append(outputEntries, pluginOutputs...)
	}

	// sitemap.xml is generated into the output directory under the same
	// condition the generation stage uses, so a copied sitemap.xml is rejected
	// rather than silently replaced later (PLAN.md source table, row 6).
	if cfg.Sitemap.Enabled && len(pages) > 0 {
		outputEntries = append(outputEntries, validation.OutputPathEntry{
			Path: "sitemap.xml", Source: "sitemap.xml (generated)",
		})
	}

	// Copy sources claim output paths too (issue #1238). Collect them here,
	// before anything is written, so a collision between a copied file and a
	// rendered page — or between two copied files — is an error rather than a
	// silent last-writer-wins overwrite.
	copyClaims, err := validation.CollectCopyClaims(validation.CopySources{
		ProjectRoot:         cfg.ProjectRoot,
		StaticDir:           staticDir,
		AssetsDir:           assetsDir,
		ContentDir:          contentDir,
		Passthrough:         cfg.Passthrough,
		ManagedDirs:         managedPassthroughDirs(cfg),
		ContentPassthroughs: contentPassthroughs,
	})
	if err != nil {
		return nil, fmt.Errorf("collecting output paths: %w", err)
	}
	copyOrigins := make(map[string]string, len(copyClaims))
	for _, c := range copyClaims {
		outputEntries = append(outputEntries, c.Entry())
		copyOrigins[c.Path] = c.Origin
	}
	ps.OutputClaims = outputEntries
	ps.CopyOrigins = copyOrigins

	if conflicts, _ := validation.DetectConflicts(outputEntries); len(conflicts) > 0 {
		return nil, formatConflicts(conflicts)
	}

	// Fire onAfterValidation — validated output manifest + mutable cascade.
	// Payload: { outputPaths: [...], cascade: { ...siteData... } }.
	// Return: { cascade: { ... } } merged into siteData. outputPaths changes
	// in the return are ignored. Fires after conflict detection passes (issue #975).
	if hooks.HasHooks(plugin.OnAfterValidation) {
		validatedPaths := make([]string, len(outputEntries))
		for i, e := range outputEntries {
			validatedPaths[i] = e.Path
		}
		err := hooks.RunEachWithTimeout(plugin.OnAfterValidation,
			func(_ int, _ *plugin.HookScope) interface{} {
				return map[string]interface{}{
					"outputPaths": validatedPaths,
					"cascade":     siteData,
				}
			},
			func(_ int, _ *plugin.HookScope, result interface{}) error {
				resultMap, ok := toGoMap(result)
				if !ok {
					return nil
				}
				for key := range resultMap {
					if key != "cascade" && key != "outputPaths" {
						return fmt.Errorf("onAfterValidation returned unrecognized key %q — only \"cascade\" and \"outputPaths\" are recognized", key)
					}
				}
				if _, hasCascade := resultMap["cascade"]; !hasCascade {
					return nil
				}
				// Read cascade from the result as it came back, not from
				// resultMap: toGoMap turns every object in it into a Go
				// map, which has no key order (issue #1401).
				cascadeVal := resultMap["cascade"]
				if om, ok := result.(*ordered.Map); ok {
					cascadeVal = om.Get("cascade")
				}
				switch cascade := cascadeVal.(type) {
				case *ordered.Map:
					for _, entry := range cascade.Entries() {
						siteData[entry.Key] = entry.Value
					}
				case map[string]interface{}:
					for k, v := range cascade {
						siteData[k] = v
					}
				default:
					return fmt.Errorf("onAfterValidation cascade must be a map, got %T", cascadeVal)
				}
				return nil
			},
		)
		if err != nil {
			return nil, fmt.Errorf("plugin hook onAfterValidation: %w", err)
		}
		// A key onDataFetched added is still not a data file's here.
		markDataOrigins(siteData, dataFileKeys)
	}

	// Output directory cleaning and creation (issue #1255). This runs after the
	// entire pre-render validation phase — output path conflicts and the
	// onAfterValidation hook, which is the last thing that can fail before a
	// page is rendered — so a build that fails validation returns with the
	// previous build's output still on disk.
	//
	// Cleaning is not mode-dependent: a full rebuild in dev cleans too, because
	// a plugin or component change re-renders every page and the clean is what
	// keeps output from the previous plugin version from surviving alongside
	// the new one.
	//
	// The guarantee stops here. A render or template failure happens after this
	// point and does empty the output directory; covering that would mean
	// building into a temp directory and swapping on success.
	if cfg.Build.CleanValue() {
		if _, statErr := os.Stat(outputDir); statErr == nil {
			if err := output.CleanOutputDir(outputDir); err != nil {
				return nil, fmt.Errorf("cleaning output directory: %w", err)
			}
		}
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return nil, fmt.Errorf("creating output directory: %w", err)
	}

	// For single-language builds, don't pass langContexts to rendering helpers
	// so combinedSiteDataForPage doesn't inject site.language or override site.title.
	var renderLangContexts []i18n.LanguageContext
	if multiLang {
		renderLangContexts = langContexts
	}

	// ── Pass 1b: content rendering per batch (steps 10-11) ──
	timer.Start("Pass 1b: content render")
	reportMessage(reporter, fmt.Sprintf("%d pages found", len(pages)))
	reportStartStage(reporter, "Rendering", len(pages))

	// Create the goldmark instance once for all batches. Hook discovery
	// and options are identical across batches since they come from the
	// same config and engine.
	var sharedGoldmark goldmark.Markdown
	contentSitePages := tmpl.NewSitePages()
	for i := range batches {
		rc := &RenderContext{
			Cfg:            cfg,
			SiteData:       siteData,
			CollectionsCtx: batches[i].collections,
			TaxonomiesCtx:  batches[i].taxonomiesCtx,
			LangContexts:   renderLangContexts,
			Pages:          pages,
			Engine:         engine,
			TemplateUsage:  templateUsage,
			Goldmark:       sharedGoldmark,
			PermalinkCfg:   permalinkCfg,
			Registry:       registry,
			SitePages:      contentSitePages,
		}
		batchRendered, renderErr := renderPages(batches[i].pages, rc, reporter)
		if renderErr != nil {
			return nil, renderErr
		}
		rendered = append(rendered, batchRendered...)
		if sharedGoldmark == nil {
			sharedGoldmark = rc.Goldmark
		}
	}
	reportEndStage(reporter)

	// Early return: no content found → zero pages
	// Still copy static/asset files so static-only sites produce output.
	if len(pages) == 0 {
		timer.Start("Static+asset copy")
		if err := static.CopyStatic(staticDir, outputDir); err != nil {
			return nil, fmt.Errorf("copying static files: %w", err)
		}
		if err := assets.ProcessAssets(assetsDir, outputDir, assetHookFn(ps.Hooks)); err != nil {
			return nil, fmt.Errorf("processing asset files: %w", err)
		}
		if len(cfg.Passthrough) > 0 {
			managedDirs := []string{
				cfg.Structure.Content,
				cfg.Structure.Layouts,
				cfg.Structure.Assets,
				cfg.Structure.Static,
				cfg.Structure.Data,
				cfg.Structure.Plugins,
				".alloy",
			}
			if err := static.CopyPassthroughWithValidation(cfg.Passthrough, cfg.ProjectRoot, outputDir, managedDirs); err != nil {
				return nil, fmt.Errorf("copying passthrough files: %w", err)
			}
		}
		if err := CheckOutput(cfg); err != nil {
			return nil, err
		}
		timer.Stop()
		r := &BuildResult{
			OutputDir:    cfg.Build.Output,
			PageCount:    0,
			Duration:     time.Since(start),
			SSRSkipped:   cfg.SSR == nil || options.SkipSSR,
			StageTimings: timer.Timings(),
			SiteData:     siteData,
			SourceData:   sourceData,
			// A site with no content still copies static, asset, and
			// passthrough files, so the watcher needs its claims (issue #1238).
			OutputClaims: outputEntries,
			CopyOrigins:  copyOrigins,
		}
		writePageManifest(cfg.ProjectRoot, nil)
		return r, nil
	}

	// Hooks between passes — all pages discovered and content-rendered
	timer.Start("Inter-pass hooks")
	// A content hook that times out is only a warning: the build goes on
	// without its changes. Record it in the cache, so alloy dev's next
	// rebuild re-renders everything (issue #1457). An error, a wrong page
	// count or an unmatched entry fails the build instead.
	warningsBefore := len(ps.Hooks.Warnings())
	if ps.Hooks.HasHooks(plugin.OnContentLoaded) {
		contentScope := computeUnionScope(ps.Hooks.ScopeFor(plugin.OnContentLoaded))
		contentPayload := serializePagesForHook(pages, contentScope)
		contentResult, err := ps.Hooks.RunWithTimeout(plugin.OnContentLoaded, contentPayload)
		if err != nil {
			return nil, fmt.Errorf("plugin hook onContentLoaded: %w", err)
		}
		if returnedPages, ok := contentResult.([]interface{}); ok {
			inputLen := len(contentPayload)
			if len(returnedPages) > inputLen {
				return nil, hookError(plugin.OnContentLoaded, fmt.Errorf("plugin hook onContentLoaded: returned %d pages but input had %d — virtual page injection must use onPagesReady instead", len(returnedPages), inputLen))
			}
			if len(returnedPages) < inputLen {
				return nil, hookError(plugin.OnContentLoaded, fmt.Errorf("plugin hook onContentLoaded: returned %d pages but input had %d — plugins must not remove pages", len(returnedPages), inputLen))
			}
			// Each entry goes to the page with its path and url (issue #1391).
			matches, err := matchHookEntries(pages, pagePayloadKeys(contentPayload), returnedPages)
			if err != nil {
				return nil, hookError(plugin.OnContentLoaded, fmt.Errorf("plugin hook onContentLoaded: %w", err))
			}
			for n, rp := range returnedPages {
				applyContentLoadedEntry(pages[matches[n]], rp)
			}
		}
	}
	if ps.Hooks.HasHooks(plugin.OnDataCascadeReady) {
		cascadeScope := computeUnionScope(ps.Hooks.ScopeFor(plugin.OnDataCascadeReady))
		cascadePayload := serializePagesForCascadeHook(pages, cascadeScope)
		cascadeResult, err := ps.Hooks.RunWithTimeout(plugin.OnDataCascadeReady, cascadePayload)
		if err != nil {
			return nil, fmt.Errorf("plugin hook onDataCascadeReady: %w", err)
		}
		if returnedPages, ok := cascadeResult.([]interface{}); ok {
			inputLen := len(cascadePayload)
			if len(returnedPages) > inputLen {
				return nil, hookError(plugin.OnDataCascadeReady, fmt.Errorf("plugin hook onDataCascadeReady: returned %d pages but input had %d — virtual page injection must use onPagesReady instead", len(returnedPages), inputLen))
			}
			if len(returnedPages) < inputLen {
				return nil, hookError(plugin.OnDataCascadeReady, fmt.Errorf("plugin hook onDataCascadeReady: returned %d pages but input had %d — plugins must not remove pages", len(returnedPages), inputLen))
			}
			// Each entry goes to the page with its path and url (issue #1391).
			matches, err := matchHookEntries(pages, cascadePayloadKeys(cascadePayload), returnedPages)
			if err != nil {
				return nil, hookError(plugin.OnDataCascadeReady, fmt.Errorf("plugin hook onDataCascadeReady: %w", err))
			}
			for n, rp := range returnedPages {
				applyCascadeEntry(pages[matches[n]], rp)
			}
		}
	}

	contentHooksFailed := len(ps.Hooks.Warnings()) > warningsBefore

	// Link translations across all language trees (only for multi-language builds)
	if len(langCodes) > 1 {
		if err := i18n.LinkTranslations(pages, langCodes); err != nil {
			log.Printf("warning: translation linking: %v", err)
		}
	}

	// Create cache early so dependency tracking hooks can populate it.
	// Hashes and template tracking are added after rendering (Stage 9).
	buildCache := cache.New()
	// Record whether this build's own read of the cascade failed, so the
	// next incremental rebuild knows its pages have no folder data
	// (issue #1324).
	buildCache.SetCascadeLoadFailed(ps.cascadeLoadFailed)
	buildCache.SetContentHooksFailed(contentHooksFailed)

	if err := fireContentTransformedHooks(pages, ps.Hooks, buildCache); err != nil {
		return nil, err
	}

	// The lists of pages were built before the hooks above: show what
	// they added (issue #1385).
	for _, batch := range batches {
		refreshListMaps(batch.listMaps, batch.paged)
	}

	// ── Pass 2: layout resolution + rendering per batch (steps 12-15) ──
	timer.Start("Pass 2: layout render")
	reportStartStage(reporter, "Layouts", len(pages))
	layoutPageIdx := 0
	layoutCache := make(map[string]tmpl.Template)
	// A new list for this pass: the hooks above may have changed pages.
	layoutSitePages := tmpl.NewSitePages()
	// Added to pages after the loop: site.pages has no taxonomy pages, in any
	// language (issue #1573).
	var taxonomyPages []*content.Page
	for _, batch := range batches {
		rc := &RenderContext{
			Cfg:            cfg,
			SiteData:       siteData,
			CollectionsCtx: batch.collections,
			TaxonomiesCtx:  batch.taxonomiesCtx,
			LangContexts:   renderLangContexts,
			Pages:          pages,
			Engine:         engine,
			TemplateUsage:  templateUsage,
			LayoutCache:    layoutCache,
			PermalinkCfg:   permalinkCfg,
			Registry:       registry,
			SitePages:      layoutSitePages,
		}
		for _, page := range batch.pages {
			var pageStart time.Time
			if reporter != nil {
				pageStart = time.Now()
			}
			layoutPath, err := tmpl.ResolveLayout(page, layoutsDir, permalinkCfg)
			if err != nil {
				// A layout the page names (front matter or _data.yaml
				// cascade) that doesn't exist fails the build (issue #1296).
				if namesLayout(page) {
					return nil, pageError(page, err)
				}
				layoutPageIdx++
				if reporter != nil {
					reportUpdate(reporter, layoutPageIdx, page.RelPath, time.Since(pageStart))
				}
				continue
			}
			if layoutPath == "" {
				layoutPageIdx++
				if reporter != nil {
					reportUpdate(reporter, layoutPageIdx, page.RelPath, time.Since(pageStart))
				}
				continue
			}

			if err := renderPageThroughLayouts(page, layoutPath, layoutsDir, rc); err != nil {
				return nil, err
			}

			if err := renderPageFormats(page, layoutsDir, rc); err != nil {
				return nil, err
			}
			layoutPageIdx++
			if reporter != nil {
				reportUpdate(reporter, layoutPageIdx, page.RelPath, time.Since(pageStart))
			}
		}

		if batch.taxonomies != nil && engine != nil {
			var taxLangCtx *i18n.LanguageContext
			if multiLang {
				taxLangCtx = &batch.ctx
			}
			taxPages, err := generateTaxonomyPages(batch.taxonomies, layoutsDir, rc, taxLangCtx)
			if err != nil {
				return nil, err
			}
			taxonomyPages = append(taxonomyPages, taxPages...)
		}
	}
	pages = append(pages, taxonomyPages...)
	reportEndStage(reporter)

	// Wait for worker pool before dispatching hooks.
	if workerPoolReady != nil {
		select {
		case <-workerPoolReady:
		default:
			reportMessage(reporter, "Waiting for plugin workers...")
			<-workerPoolReady
		}
	}

	// Dispatch onPageRendered, onFormatRendered, and single-format writeback.
	timer.Start("Post-render hooks")
	if err := dispatchPostRenderHooks(pages, ps.Hooks, buildCache, reporter, func(err error) error {
		return err
	}); err != nil {
		return nil, err
	}

	// Phase 2: SSR runs when configured and BuildOptions.SkipSSR is false.
	// Must run before output writing so transformed HTML reaches disk
	// (spec §6: Phase 1 → Phase 2 → Phase 3).
	timer.Start("SSR (Phase 2)")
	ssrSkipped := cfg.SSR == nil || options.SkipSSR
	if cfg.SSR != nil && !options.SkipSSR {
		intermediateHTML := make(map[string]string, len(pages))
		for _, page := range pages {
			if len(page.RenderedBody) > 0 {
				intermediateHTML[renderedContentKey(page)] = page.HTML()
			}
		}

		finalHTML, err := BuildPhase2(intermediateHTML, cfg.SSR)
		if err != nil {
			return nil, fmt.Errorf("ssr phase 2: %w", err)
		}

		for _, page := range pages {
			if transformed, ok := finalHTML[renderedContentKey(page)]; ok {
				page.SetRenderedBody([]byte(transformed))
			}
		}
		ssrSkipped = false
	}

	// Capture rendered content BEFORE output writing so pages are available
	// before ReleaseRenderedBody nils them (issue #1107).
	var renderedContent map[string]string
	var formatContent map[string]map[string]string
	if options.CaptureRenderedContent {
		renderedContent = make(map[string]string, len(pages))
		formatContent = make(map[string]map[string]string)
		for _, page := range pages {
			if len(page.RenderedBody) > 0 {
				renderedContent[renderedContentKey(page)] = page.HTML()
			}
			if len(page.FormatBodies) > 0 {
				key := renderedContentKey(page)
				formatContent[key] = make(map[string]string, len(page.FormatBodies))
				for format, body := range page.FormatBodies {
					formatContent[key][format] = string(body)
				}
			}
		}
	}

	// Taxonomy output paths, recorded in the cache so a rebuild can delete a
	// term page no page uses any more (issue #1347). Taken before writing,
	// which releases the format bodies.
	taxOutputs := taxonomyOutputPaths(pages)

	// Read the links in the finished pages, before writing releases them
	// (issue #1561).
	timer.Start("Link reading")
	read := readLinks(cfg, pages)

	// Stage 6: Output writing
	timer.Start("Output writing")
	reportStartStage(reporter, "Writing", len(pages))
	dirCache := output.NewDirectoryCache()
	writeIdx := 0
	for _, page := range pages {
		var pageStart time.Time
		if reporter != nil {
			pageStart = time.Now()
		}
		if !output.ShouldWrite(page.URL) {
			page.ReleaseRenderedBody()
			writeIdx++
			if reporter != nil {
				reportUpdate(reporter, writeIdx, page.RelPath, time.Since(pageStart))
			}
			continue
		}
		outPath := output.ComputeOutputPath(page.URL)
		if err := output.WriteFileCached(outputDir, outPath, page.RenderedBody, dirCache); err != nil {
			return nil, fmt.Errorf("writing output %s: %w", outPath, err)
		}
		// Write additional output formats (spec §1e)
		for format, body := range page.FormatBodies {
			fmtPath := formatOutputPath(outPath, format)
			if err := output.WriteFileCached(outputDir, fmtPath, body, dirCache); err != nil {
				return nil, fmt.Errorf("writing %s output %s: %w", format, fmtPath, err)
			}
		}
		// Write alias output paths (same content at additional URLs)
		aliases, err := permalink.ResolveAliases(page)
		if err != nil {
			return nil, fmt.Errorf("resolving aliases for %s: %w", page.RelPath, err)
		}
		if len(aliases) > 0 {
			if err := output.WriteAliasesCached(outputDir, aliases, page.RenderedBody, dirCache); err != nil {
				return nil, fmt.Errorf("writing aliases for %s: %w", page.RelPath, err)
			}
		}
		page.ReleaseRenderedBody()
		writeIdx++
		if reporter != nil {
			reportUpdate(reporter, writeIdx, page.RelPath, time.Since(pageStart))
		}
	}
	reportEndStage(reporter)

	// Steps 16-18b: Synchronous static/asset/passthrough copy (issue #507).
	// Runs as its own stage after rendering and hooks — no cross-stage overlap.
	timer.Start("Static+asset copy")
	reportStartStage(reporter, "Copying", -1)
	reportMessage(reporter, "Copying static files…")
	if err := static.CopyStatic(staticDir, outputDir); err != nil {
		reportEndStage(reporter)
		return nil, fmt.Errorf("copying static files: %w", err)
	}
	if err := assets.ProcessAssets(assetsDir, outputDir, assetHookFn(ps.Hooks)); err != nil {
		reportEndStage(reporter)
		return nil, fmt.Errorf("processing asset files: %w", err)
	}
	if len(cfg.Passthrough) > 0 {
		if err := static.CopyPassthroughWithValidation(cfg.Passthrough, cfg.ProjectRoot, outputDir, managedPassthroughDirs(cfg)); err != nil {
			reportEndStage(reporter)
			return nil, fmt.Errorf("copying passthrough files: %w", err)
		}
	}

	// Copy content-colocated passthrough files (depends on content discovery)
	var contentPassthroughPaths []string
	for _, f := range contentPassthroughs {
		if err := fileutil.CopyFile(f.Src, filepath.Join(outputDir, f.Rel)); err != nil {
			reportEndStage(reporter)
			return nil, fmt.Errorf("copying content passthrough %s: %w", f.Rel, err)
		}
		contentPassthroughPaths = append(contentPassthroughPaths, f.Rel)
	}
	reportEndStage(reporter)

	// Stage 8: Sitemap generation
	timer.Start("Sitemap")
	reportStartStage(reporter, "Finalizing", -1)
	if cfg.Sitemap.Enabled && len(pages) > 0 {
		reportMessage(reporter, "Generating sitemap…")
		sitemapXML, err := output.GenerateSitemap(pages, cfg.Sitemap, cfg.BaseURL)
		if err != nil {
			reportEndStage(reporter)
			return nil, fmt.Errorf("generating sitemap: %w", err)
		}
		if err := output.WriteFile(outputDir, "sitemap.xml", sitemapXML); err != nil {
			reportEndStage(reporter)
			return nil, fmt.Errorf("writing sitemap: %w", err)
		}
	}

	// Stage 9: Build in-memory cache for incremental rebuilds
	timer.Start("Cache")
	for _, page := range pages {
		buildCache.SetHash(page.RelPath, cache.HashContent(page.Content))
	}
	for relPath, h := range frontMatterHashes {
		buildCache.SetFrontMatterHash(relPath, h)
	}
	buildCache.SetTaxonomyOutputs(taxOutputs)
	for pagePath, layoutPaths := range templateUsage {
		for _, layoutPath := range layoutPaths {
			buildCache.TrackTemplateUsage(pagePath, layoutPath)
		}
	}
	// Track virtual page RelPaths and dependencies so the first
	// BuildIncremental after Build() can do selective rendering
	// (issues #970, #1058). Build→BuildIncremental cache handoff
	// in cmd/dev.go.
	trackVirtualPages(buildCache, pages, discoveredPaths)

	reportEndStage(reporter)

	timer.Start("Output check")
	if err := CheckOutput(cfg); err != nil {
		return nil, err
	}

	// List each page this build made, with the file it came from, for
	// .alloy/page-manifest.json (issue #1557).
	timer.Start("Link check")
	manifest := manifestPages(cfg, pages, langCodes, layoutsDir, permalinkCfg)
	if engine != nil {
		for i := range batches {
			if batches[i].taxonomies == nil {
				continue
			}
			var taxLangCtx *i18n.LanguageContext
			if multiLang {
				taxLangCtx = &batches[i].ctx
			}
			manifest = append(manifest, taxonomyManifestPages(cfg, batches[i].taxonomies, taxLangCtx, layoutsDir)...)
		}
	}
	linked := linkedPages(manifest, read, nil)
	addLinkedFrom(manifest, linked)
	buildCache.SetLinks(linked, drafts, unwrittenFormats(pages, layoutsDir, permalinkCfg))
	buildCache.SetPluginOutputs(pluginOutputs)
	broken := CheckLinks(cfg, buildCache, outputEntries)
	// alloy dev goes on, so a page can link to one that isn't written yet.
	if len(broken) > 0 && cfg.Links.FailOnBroken && !cfg.Dev {
		return nil, &builderr.Error{Stage: builderr.StageLinks, Err: &brokenLinksError{broken}}
	}

	timer.Stop()

	result := &BuildResult{
		OutputDir:           cfg.Build.Output,
		PageCount:           len(pages),
		Duration:            time.Since(start),
		SSRSkipped:          ssrSkipped,
		PagesRendered:       rendered,
		RenderedContent:     renderedContent,
		FormatContent:       formatContent,
		ContentPassthroughs: contentPassthroughPaths,
		StageTimings:        timer.Timings(),
		Cache:               buildCache,
		SiteData:            siteData,
		SourceData:          sourceData,
		OutputClaims:        outputEntries,
		CopyOrigins:         copyOrigins,
		BrokenLinks:         broken,
	}

	reportSummary(reporter, result.PageCount, result.Duration, 0)

	// Fire onBuildComplete hook with a trimmed payload — no rendered HTML,
	// cache, or site data (issue #1098).
	if _, err := ps.Hooks.RunWithTimeout(plugin.OnBuildComplete, buildCompletePayload(result)); err != nil {
		return nil, fmt.Errorf("plugin hook onBuildComplete: %w", err)
	}

	// A failed build returned above, so the last good manifest stays in place.
	writePageManifest(cfg.ProjectRoot, manifest)

	// Log any plugin timeout warnings
	for _, w := range ps.Hooks.Warnings() {
		log.Printf("warning: %s", w)
	}
	LogBrokenLinks(broken)

	return result, nil
}

// planContentFiles pairs each non-content file that discovery found in dir with
// its place in the output, where prefix is the language's (issue #1655).
func planContentFiles(dir, prefix string, rels []string) []static.PlannedCopy {
	files := make([]static.PlannedCopy, 0, len(rels))
	for _, rel := range rels {
		files = append(files, static.PlannedCopy{Src: filepath.Join(dir, rel), Rel: prefix + rel})
	}
	return files
}

// BuildWithContent runs the pipeline with injected content for testing.
// The content map keys are source paths, values are raw file content.
func BuildWithContent(cfg *config.Config, contentMap map[string]string, opts ...BuildOptions) (*BuildResult, error) {
	if len(opts) > 1 {
		return nil, fmt.Errorf("accepts at most one BuildOptions value, got %d", len(opts))
	}

	if len(contentMap) == 0 {
		start := time.Now()
		config.ApplyDefaults(cfg)
		skipSSR := cfg.SSR == nil
		if len(opts) > 0 && opts[0].SkipSSR {
			skipSSR = true
		}
		return &BuildResult{
			OutputDir:  cfg.Build.Output,
			PageCount:  0,
			Duration:   time.Since(start),
			SSRSkipped: skipSSR,
		}, nil
	}

	tmpDir, err := os.MkdirTemp("", "alloy-build-*")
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

	cfgCopy := *cfg
	cfgCopy.ProjectRoot = tmpDir

	if len(opts) == 0 {
		opts = []BuildOptions{{CaptureRenderedContent: true}}
	} else {
		optsCopy := opts[0]
		optsCopy.CaptureRenderedContent = true
		opts = []BuildOptions{optsCopy}
	}

	return Build(&cfgCopy, opts...)
}

// batchContext holds the per-batch pipeline state produced by applyBatchContext.
type batchContext struct {
	Collections   map[string]interface{}
	Taxonomies    map[string]*collection.TaxonomyCollection
	TaxonomiesCtx map[string]interface{}
	// listMaps holds the map each list above has for a page, to fill
	// again after the content hooks (issue #1385).
	listMaps []listMap
}

// applyFolderData merges the site's data and that of the page's folders into
// its front matter.
func applyFolderData(page *content.Page, ps *PipelineState) {
	var dirData map[string]interface{}
	if len(ps.CascadeData) > 0 {
		dirData = cascade.FindCascadeData(ps.CascadeData, ps.ContentBase, page.RelPath)
	}
	pctx := cascade.BuildContext(ps.SiteData, dirData, page.FrontMatter)
	page.FrontMatter = pctx.ToMap()
}

// applyBatchContext applies cascade data, runs onPagesReady hook for virtual
// page injection, then builds collections and taxonomies for a set of pages.
// Used in both Build()'s per-batch loop and BuildIncremental().
// Returns the updated pages slice (which may have grown via virtual page injection)
// and the batch context.
// applyBatchContext applies data cascade, fires onPagesReady, and builds taxonomy context.
// In multi-language builds this runs once per language batch — plugins receive only that
// language's pages, not the full site. Cross-language virtual page injection is not supported.
func applyBatchContext(pages []*content.Page, cfg *config.Config, ps *PipelineState, permalinkCfg map[string]string) ([]*content.Page, *batchContext, error) {
	for _, page := range pages {
		applyFolderData(page, ps)
	}

	if ps.Hooks.HasHooks(plugin.OnPagesReady) {
		var err error
		pages, err = runOnPagesReady(pages, ps)
		if err != nil {
			return nil, nil, err
		}
	}

	// A page whose URL wasn't resolved here, such as one onPagesReady
	// added, gets its slug now, so lists of pages have it (issue #1569).
	for _, page := range pages {
		if page.Slug == "" {
			page.Slug = permalink.ResolveSlug(page)
		}
	}

	bc := &batchContext{}
	bc.Collections = buildCollectionsContext(pages, permalinkCfg, collectionNames(cfg), cfg.Collections, &bc.listMaps)
	if cfg.Taxonomies != nil {
		bc.Taxonomies = collection.BuildTaxonomies(pages, cfg.Taxonomies)
		bc.TaxonomiesCtx = buildTaxonomiesContext(bc.Taxonomies, &bc.listMaps)
		if cfg.Verbose {
			for taxName, tc := range bc.Taxonomies {
				totalPages := 0
				for _, termPages := range tc.Terms {
					totalPages += len(termPages)
				}
				log.Printf("taxonomy %q: %d terms, %d page assignments", taxName, len(tc.Terms), totalPages)
			}
		}
	}
	return pages, bc, nil
}

// resolvePagePermalink resolves the permalink for a single page using its
// nearest cascade data from _data.yaml. Shared by Build and BuildIncremental.
// cascadeLookupPath overrides the path used for FindCascadeData when the
// page's RelPath has been stripped (e.g., lang prefix removed for token
// resolution) but cascade lookup needs the original path (issue #914).
func resolvePagePermalink(page *content.Page, ps *PipelineState, renderer permalink.PermalinkRenderer, cascadeLookupPath ...string) (string, error) {
	lookupPath := page.RelPath
	if len(cascadeLookupPath) > 0 {
		lookupPath = cascadeLookupPath[0]
	}
	pageCascade := cascade.FindCascadeData(ps.CascadeData, ps.ContentBase, lookupPath)
	// page.slug is the :slug token's value (issue #1569), so it's worked out
	// here, from what the URL is worked out from, before directory data is
	// merged in.
	if page.Slug == "" {
		page.Slug = permalink.ResolveSlug(page)
	}
	return permalink.ResolveFromCascade(page, pageCascade, renderer)
}

// withLanguagePrefix puts prefix, a language's OutputPrefix, in front of a
// page's URL. An empty URL and one on another site stay as they are.
func withLanguagePrefix(url, prefix string) string {
	if url == "" || strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "//") {
		return url
	}
	return "/" + prefix + strings.TrimPrefix(url, "/")
}

// taxonomyOutputPaths returns the output paths, each format included, of the
// generated taxonomy pages among pages (issue #1347).
func taxonomyOutputPaths(pages []*content.Page) []string {
	var paths []string
	for _, page := range pages {
		if page.RelPath != "" || (page.Kind != "taxonomy" && page.Kind != "taxonomy_term") {
			continue
		}
		if !output.ShouldWrite(page.URL) {
			continue
		}
		outPath := output.ComputeOutputPath(page.URL)
		paths = append(paths, outPath)
		for format := range page.FormatBodies {
			paths = append(paths, formatOutputPath(outPath, format))
		}
	}
	return paths
}

// taxonomyClaims returns an output path claim for every taxonomy page one
// language batch generates. urlPrefix is that language's output prefix.
func taxonomyClaims(cfg *config.Config, taxonomies map[string]*collection.TaxonomyCollection, urlPrefix string) []validation.OutputPathEntry {
	var entries []validation.OutputPathEntry
	for taxName, tc := range taxonomies {
		taxCfg := cfg.Taxonomies[taxName]
		if taxCfg == nil {
			continue
		}
		taxPages := collection.GenerateTaxonomyPages(tc, taxCfg)
		for _, tp := range taxPages {
			taxURL := tp.URL
			if urlPrefix != "" {
				taxURL = "/" + urlPrefix + strings.TrimPrefix(taxURL, "/")
			}
			outPath := output.ComputeOutputPath(taxURL)
			source := "taxonomy:" + taxName
			if tp.Kind == "taxonomy_term" {
				if t, ok := tp.FrontMatter["title"].(string); ok {
					source += "/" + t
				}
			}
			entries = append(entries, validation.OutputPathEntry{
				Path:   outPath,
				Source: source,
			})
		}
	}
	return entries
}

// buildPermalinkCfg builds a section-to-pattern permalink map by extracting
// permalink patterns from cascade _data.yaml. Only top-level section
// directories are extracted (e.g. content/blog/ → "blog"). Nested patterns
// are not included — this map is used by buildCollectionsContext (collection
// membership via date-token detection) and ResolveLayout (layout auto-detection),
// which only need section-level granularity. Permalink resolution uses
// per-page cascade data via resolvePagePermalink instead.
func buildPermalinkCfg(ps *PipelineState) map[string]string {
	result := make(map[string]string)
	for key, data := range ps.CascadeData {
		pattern, ok := data["permalink"].(string)
		if !ok || pattern == "" {
			continue
		}
		trimmed := strings.TrimPrefix(key, ps.ContentBase+"/")
		trimmed = strings.TrimSuffix(trimmed, "/")
		if trimmed == "" {
			result["default"] = pattern
		} else if !strings.Contains(trimmed, "/") {
			result[trimmed] = pattern
		}
	}
	return result
}

// newPermalinkRenderer creates a PermalinkRenderer from the configured template
// engine. When engine is nil, falls back to Liquid-only RenderTemplate.
// Applies html.UnescapeString to output. It was added because Go templates
// escaped &, < and > in URL paths; it stays now that Liquid is the only engine
// (issue #1285). Recovers panics from malformed templates to return an
// actionable error.
func newPermalinkRenderer(engine tmpl.TemplateEngine) permalink.PermalinkRenderer {
	if engine != nil {
		return func(source string, ctx map[string]interface{}) (result string, err error) {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("template permalink panic: %v", r)
				}
			}()
			tpl, err := engine.Parse("_permalink", []byte(source))
			if err != nil {
				return "", err
			}
			out, err := tpl.Render(ctx)
			if err != nil {
				return "", err
			}
			return html.UnescapeString(string(out)), nil
		}
	}
	return func(source string, ctx map[string]interface{}) (result string, err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("template permalink panic: %v", r)
			}
		}()
		return tmpl.RenderTemplate(source, "_permalink", ctx)
	}
}

// trackVirtualPages records virtual page RelPaths and their source file
// dependencies in the cache. Shared by Build() and BuildIncremental().
func trackVirtualPages(c *cache.Cache, pages []*content.Page, discoveredPaths map[string]bool) {
	for _, p := range pages {
		if p.RelPath == "" {
			continue
		}
		if !discoveredPaths[p.RelPath] {
			c.TrackVirtualPage(p.RelPath)
			for _, dep := range p.Dependencies {
				c.TrackVirtualDependency(p.RelPath, dep)
			}
		}
	}
}

// resolveDir resolves a relative directory against the project root.
// If projectRoot is empty, the directory is returned as-is (relative to CWD).
func resolveDir(projectRoot, dir string) string {
	if projectRoot == "" || filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(projectRoot, dir)
}

// validateOutputDir ensures the output directory doesn't conflict with
// managed project directories (content, layouts, assets, static, data,
// plugins, .alloy cache).
func validateOutputDir(cfg *config.Config) error {
	managedDirs := []string{
		cfg.Structure.Content,
		cfg.Structure.Layouts,
		cfg.Structure.Plugins,
		".alloy",
	}
	if cfg.Structure.Assets != "" {
		managedDirs = append(managedDirs, cfg.Structure.Assets)
	}
	if cfg.Structure.Static != "" {
		managedDirs = append(managedDirs, cfg.Structure.Static)
	}
	if cfg.Structure.Data != "" {
		managedDirs = append(managedDirs, cfg.Structure.Data)
	}

	outputClean := filepath.Clean(cfg.Build.Output)
	for _, managed := range managedDirs {
		managedClean := filepath.Clean(managed)
		// Check for exact match or parent/child nesting — not substring.
		// "my_content_site" must NOT match "content", but "content" and
		// "content/output" must match.
		if outputClean == managedClean ||
			strings.HasPrefix(outputClean, managedClean+string(filepath.Separator)) ||
			strings.HasPrefix(managedClean, outputClean+string(filepath.Separator)) {
			return fmt.Errorf("output directory %q conflicts with managed directory %q", outputClean, managedClean)
		}
	}

	return nil
}

// assetHookFn returns a per-asset hook callback for ProcessAssets. If no
// onAssetProcess hooks are registered, returns nil (plain copy). Otherwise each
// asset is dispatched through the hook chain via RunEachWithTimeout — the path
// is preserved across chained hooks so every plugin receives {path, content}
// regardless of what the previous hook returned. Only "content" from the return
// value is applied; path changes are ignored.
func assetHookFn(hooks *plugin.HookRegistry) func(assets.AssetFile) (assets.AssetFile, error) {
	if hooks == nil || !hooks.HasHooks(plugin.OnAssetProcess) {
		return nil
	}
	return func(af assets.AssetFile) (assets.AssetFile, error) {
		currentContent := string(af.Content)

		err := hooks.RunEachWithTimeout(plugin.OnAssetProcess,
			func(i int, scope *plugin.HookScope) interface{} {
				return plugin.HookAssetPayload{
					Path:    af.Path,
					Content: currentContent,
				}
			},
			func(i int, scope *plugin.HookScope, result interface{}) error {
				if newContent, ok := extractAssetContent(result); ok {
					currentContent = newContent
				}
				return nil
			},
		)
		if err != nil {
			return af, fmt.Errorf("plugin hook onAssetProcess: %w", err)
		}
		af.Content = []byte(currentContent)
		return af, nil
	}
}

// extractAssetContent extracts the "content" key from a hook result.
// Handles both map[string]interface{} (QuickJS/WASM) and *ordered.Map (Node bridge).
// Returns ("", false) when the result is nil, not a map, or has no "content" key.
func extractAssetContent(result interface{}) (string, bool) {
	switch m := result.(type) {
	case map[string]interface{}:
		if c, exists := m["content"]; exists {
			if s, ok := c.(string); ok {
				return s, true
			}
			log.Printf("warning: onAssetProcess: content key exists but is %T, not string — original content preserved", c)
		}
	case *ordered.Map:
		if c, exists := m.GetValue("content"); exists {
			if s, ok := c.(string); ok {
				return s, true
			}
			log.Printf("warning: onAssetProcess: content key exists but is %T, not string — original content preserved", c)
		}
	}
	return "", false
}

// managedPassthroughDirs lists the directories Alloy manages itself. A
// passthrough whose source resolves inside one of these is skipped rather than
// copied, so both the copy stage and output path claim collection must apply
// the same list or a skipped mapping gets reported as conflicting.
func managedPassthroughDirs(cfg *config.Config) []string {
	return []string{
		cfg.Structure.Content,
		cfg.Structure.Layouts,
		cfg.Structure.Assets,
		cfg.Structure.Static,
		cfg.Structure.Data,
		cfg.Structure.Plugins,
		".alloy",
	}
}

// formatConflicts renders every output path conflict with every source that
// claims it. Reporting only the first conflict, or only its first two sources,
// leaves the author fixing one collision per build with no idea how many
// remain (issue #1238).
func formatConflicts(conflicts []validation.Conflict) error {
	var b strings.Builder
	if len(conflicts) == 1 {
		b.WriteString("output path conflict detected:\n")
	} else {
		fmt.Fprintf(&b, "output path conflicts detected (%d):\n", len(conflicts))
	}
	for i, c := range conflicts {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "  %s is claimed by:\n", c.Path)
		for j, src := range c.Sources {
			fmt.Fprintf(&b, "    %d. %s\n", j+1, src)
		}
	}
	b.WriteString("\nResolve by renaming one source, adjusting a passthrough \"to\" path, or removing one source.")
	return errors.New(b.String())
}

// sourceCacheEntry names a rest or graphql source's entry in
// .alloy/fetch-cache/: its type, then a hash of the type, URL, endpoint,
// query and headers as written, so with the names of the headers' variables
// and not their values. The name is safe as a file name on every platform,
// and a change to any of them starts a new entry (issue #1560).
func sourceCacheEntry(src *config.SourceConfig) string {
	h := sha256.New()
	parts := []string{src.Type, src.URL, src.Endpoint, src.Query}
	for _, name := range slices.Sorted(maps.Keys(src.Headers)) {
		parts = append(parts, name, src.Headers[name])
	}
	for _, part := range parts {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return src.Type + "-" + hex.EncodeToString(h.Sum(nil))
}
