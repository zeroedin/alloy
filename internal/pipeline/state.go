package pipeline

import (
	"fmt"
	"log"
	"path/filepath"

	"github.com/zeroedin/alloy/internal/cascade"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/plugin"
	tmpl "github.com/zeroedin/alloy/internal/template"
	"github.com/zeroedin/alloy/internal/validation"
)

// PipelineState holds shared state initialized once per build.
// Used by both Build() and BuildIncremental() to avoid duplicating setup.
type PipelineState struct {
	Engine      tmpl.TemplateEngine
	Registry    *plugin.Registry
	Hooks       *plugin.HookRegistry
	CascadeData map[string]map[string]interface{}
	// SiteData is site.data before onAfterValidation. Pages get their data
	// from it, pagination its items, and plugins have it as alloy.data.
	SiteData map[string]interface{}
	// TemplateData is site.data as templates read it, with what
	// onAfterValidation changed, or nil when that's SiteData. alloy dev sets
	// both from the last full build (issue #1681).
	TemplateData map[string]interface{}
	// SourceData holds each source's value by its site.data key, as last
	// fetched and before onDataFetched. A data file edit reloads only the
	// data files, and puts these back over them (issue #1402).
	SourceData  map[string]interface{}
	ContentDir  string
	ContentBase string

	// cascadeLoadFailed is set when this state couldn't load the _data.yaml
	// cascade, at creation or on an incremental reload (issue #1306). Pages
	// rendered then had no folder data, so the next incremental rebuild that
	// loads the cascade renders every page. It is cleared once that rebuild
	// succeeds. A Build records its own failure in its cache instead
	// (issue #1324).
	cascadeLoadFailed bool
	// dataFileKeys holds the top-level keys of site.data that come from
	// data files (the data directory and data.files), as last loaded. A
	// data hook's result reads size and first by them (issue #1396).
	dataFileKeys map[string]bool
	// dataErr is why the data files don't load, nil once they do. SiteData
	// then still holds the last good data, until a rebuild has loaded the
	// new: dataPending is set until then (issue #1608).
	dataErr     error
	dataPending bool

	// OutputClaims is every output path claimed by the last full build, with
	// the source that claimed it. It outlives Build() so the dev server's
	// recopy path can check a destination before writing it (issue #1238) —
	// the watcher copies static, asset, and passthrough files directly, and
	// BuildIncremental copies none of them.
	OutputClaims []validation.OutputPathEntry

	// CopyOrigins maps a copied output path to the project-relative source file
	// that produces it.
	CopyOrigins map[string]string
}

// UseBuildData makes the state use the data of result, a full build.
func (ps *PipelineState) UseBuildData(result *BuildResult) {
	if ps == nil || result == nil || result.SiteData == nil {
		return
	}
	ps.SiteData = result.PreHookData
	ps.TemplateData = result.SiteData
	ps.SourceData = result.SourceData
	if ps.Registry == nil {
		return
	}
	for _, rt := range ps.Registry.Runtimes() {
		if err := rt.SetSiteData(ps.SiteData); err != nil {
			log.Printf("warning: updating plugin site data: %v", err)
		}
	}
}

// DataError returns why the data files didn't load when a rebuild last read
// them, or nil. alloy dev shows it until they load again, whatever else is
// edited (issue #1608).
func (ps *PipelineState) DataError() error {
	if ps == nil {
		return nil
	}
	return ps.dataErr
}

// RecheckData returns DataError as it is now, after a rebuild that failed: it
// can have stopped before it read the data files, which may be fixed since.
func (ps *PipelineState) RecheckData(cfg *config.Config) error {
	if ps == nil {
		return nil
	}
	if ps.dataPending {
		_, ps.dataErr = loadSiteData(cfg)
	}
	return ps.dataErr
}

// ConflictFor reports the existing claim on an output path when a new source
// would collide with it, or ok=false when the path is free or already claimed
// by that same source. relPath is output-relative and slash-separated.
func (ps *PipelineState) ConflictFor(relPath, source string) (existing string, ok bool) {
	if ps == nil {
		return "", false
	}
	for _, e := range ps.OutputClaims {
		if e.Path == relPath && e.Source != source {
			return e.Source, true
		}
	}
	return "", false
}

// DiscoverPlugins creates a plugin registry and hook system, discovers
// plugins on disk, and loads them into the hook registry.
// Returns warnings for the caller to log (respects --quiet).
func DiscoverPlugins(cfg *config.Config) (*plugin.Registry, *plugin.HookRegistry, []string) {
	hooks := plugin.NewHookRegistry()
	hooks.SetTimeout(cfg.Plugins.Timeout)
	pluginsDir := resolveDir(cfg.ProjectRoot, cfg.Structure.Plugins)
	registry := plugin.NewRegistry(pluginsDir)
	registry.SetPluginsDirRel(cfg.Structure.Plugins)
	if cfg.ProjectRoot != "" {
		registry.SetProjectRoot(cfg.ProjectRoot)
		registry.SetWASMCacheDir(resolveDir(cfg.ProjectRoot, ".alloy/wasm-cache"))
	}
	var warnings []string
	// A plugins folder that can't be read is in registry.LoadErrors, which
	// fails the build (issue #1487).
	_ = registry.DiscoverPlugins()
	for _, w := range registry.LoadPlugins(hooks) {
		warnings = append(warnings, w)
	}
	return registry, hooks, warnings
}

// InitPipelineState creates the template engine with plugin extensions,
// loads cascade and site data. Shared by Build() and BuildIncremental().
func InitPipelineState(cfg *config.Config, registry *plugin.Registry, hooks *plugin.HookRegistry) (*PipelineState, error) {
	engine, err := createEngine(cfg)
	if err != nil {
		return nil, err
	}
	tmpl.RegisterAssetFilters(cfg.ProjectRoot, cfg.Structure.Static, cfg.Structure.Assets, cfg.Structure.Content)
	tmpl.RegisterURLFilters(cfg.BaseURL)
	if err := registerPluginExtensions(registry, engine); err != nil {
		return nil, err
	}

	contentDir := resolveDir(cfg.ProjectRoot, cfg.Structure.Content)
	cascadeData, cascadeErr := cascade.LoadDirectoryCascade(contentDir)
	if cascadeErr != nil {
		log.Printf("warning: loading cascade data: %v", cascadeErr)
	}

	siteData, siteDataErr := loadSiteData(cfg)
	if siteDataErr != nil {
		return nil, siteDataErr
	}

	return &PipelineState{
		Engine:      engine,
		Registry:    registry,
		Hooks:       hooks,
		CascadeData: cascadeData,
		SiteData:    siteData,
		ContentDir:  contentDir,
		ContentBase: filepath.Base(contentDir),
		// alloy dev creates its state right after the initial Build, which
		// read the same files, so a load error here means that build
		// rendered every page without folder data (issue #1306).
		cascadeLoadFailed: cascadeErr != nil,
		dataFileKeys:      topLevelKeys(siteData),
	}, nil
}

func createEngine(cfg *config.Config) (tmpl.TemplateEngine, error) {
	engine := tmpl.NewLiquidEngineWithIncludes(resolveDir(cfg.ProjectRoot, cfg.Structure.Layouts))
	tmpl.InitMarkdownify(content.MarkdownOptions{
		Unsafe:         cfg.Content.Markdown.Goldmark.UnsafeValue(),
		Typographer:    cfg.Content.Markdown.Goldmark.Typographer,
		AutoHeadingID:  cfg.Content.Markdown.Goldmark.AutoHeadingIDValue(),
		CustomElements: cfg.Content.Markdown.Goldmark.CustomElementsValue(),
	})
	if err := tmpl.RegisterBuiltinFilters(engine); err != nil {
		return nil, fmt.Errorf("registering template filters: %w", err)
	}
	tmpl.RegisterInlineTag(engine)
	return engine, nil
}

func registerPluginExtensions(registry *plugin.Registry, engine tmpl.TemplateEngine) error {
	for _, rt := range registry.Runtimes() {
		for _, filterName := range rt.RegisteredFilters() {
			name := filterName
			runtime := rt
			if err := engine.AddFilter(name, func(input interface{}, args ...interface{}) interface{} {
				result, err := runtime.CallFilter(name, input, args...)
				if err != nil {
					panic(tmpl.NewPluginCallError("filter", name, err))
				}
				return result
			}); err != nil {
				return fmt.Errorf("registering plugin filter %q: %w", name, err)
			}
		}
		for _, scName := range rt.RegisteredShortcodes() {
			name := scName
			runtime := rt
			if err := engine.AddTag(name, func(args []string, content string) string {
				result, err := runtime.CallShortcode(name, args, content)
				if err != nil {
					panic(tmpl.NewPluginCallError("shortcode", name, err))
				}
				return result
			}); err != nil {
				return fmt.Errorf("registering plugin shortcode %q: %w", name, err)
			}
		}
	}
	return nil
}
