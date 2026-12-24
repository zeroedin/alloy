package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/tetratelabs/wazero"

	"github.com/zeroedin/alloy/internal/fetch"
)

// PluginTier represents the execution tier of a plugin.
type PluginTier int

const (
	// TierBuiltIn is Tier 1: Go built-in filters compiled into the binary.
	TierBuiltIn PluginTier = iota + 1
	// TierInProcess is Tier 2: In-process plugins via wazero (QuickJS or WASM).
	TierInProcess
	// TierNode is Tier 3: Node subprocess plugins via IPC bridge.
	TierNode
)

// PluginRuntime distinguishes sub-types within a tier.
type PluginRuntime string

const (
	RuntimeGoBuiltIn PluginRuntime = "go"
	RuntimeQuickJS   PluginRuntime = "quickjs"
	RuntimeWASM      PluginRuntime = "wasm"
	RuntimeNode      PluginRuntime = "node"
)

// PluginInfo describes a discovered plugin file.
type PluginInfo struct {
	Path    string        // File path relative to plugins dir
	Name    string        // Plugin name (filename without extension)
	Tier    PluginTier    // Execution tier
	Runtime PluginRuntime // Specific runtime within the tier
}

// PluginFilterRuntime is the interface for plugin runtimes that can provide
// filters, shortcodes, and hooks to the template engine and hook registry.
// QuickJSRuntime, WASMRuntime, and NodeRuntime all implement this interface.
type PluginFilterRuntime interface {
	RegisteredFilters() []string
	CallFilter(name string, input interface{}, args ...interface{}) (interface{}, error)
	RegisteredShortcodes() []string
	CallShortcode(name string, args []string, innerContent string) (string, error)
	RegisteredHooks() []string
	// SetSiteData injects site data so plugins can access it (e.g. alloy.data in JS).
	// Implementations must treat nil as an empty map. Data values must be JSON-serializable.
	SetSiteData(data map[string]interface{}) error
}

// HookDetailer is implemented by runtimes that can report hook priorities.
// Runtimes without priority support fall back to RegisteredHooks() with default priority 50.
type HookDetailer interface {
	RegisteredHookDetails() []HookRegistration
}

// EvalWarner is implemented by runtimes that collect warnings during plugin evaluation.
type EvalWarner interface {
	EvalWarnings() []string
}

// initializedPlugin pairs a discovered plugin with its Phase-A-initialized runtime.
type initializedPlugin struct {
	info    PluginInfo
	runtime PluginFilterRuntime
}

// Registry manages plugin discovery and loading.
type Registry struct {
	pluginsDir     string
	pluginsDirRel  string // config-relative path for source attribution
	projectRoot    string
	plugins        []PluginInfo
	filterRegistry map[string]string // filter name → source
	conflictWarns  []string
	runtimes       []PluginFilterRuntime          // loaded runtimes for filter/shortcode bridging
	preInitialized []initializedPlugin            // Phase A results, consumed by LoadPlugins
	phaseADone     bool                           // true after InitRuntimes completes
	wasmCacheDir   string                         // persistent compilation cache for WASM modules
	wasmCache      wazero.CompilationCache        // shared cache, closed in Close()
	loadErrors     []error                        // plugins that failed to load (issue #1468)
	discoverErr    error                          // the plugins folder couldn't be read (issue #1487)
	runtimeNames   []string                       // each runtime's plugin name, as runtimes
	runtimeFiles   map[PluginFilterRuntime]string // each runtime's plugin file, from the project root
	hookNames      []map[string]bool              // each runtime's hooks wired in so far, as runtimes
}

// NewRegistry creates a plugin registry for the given plugins directory.
func NewRegistry(pluginsDir string) *Registry {
	return &Registry{
		pluginsDir:     pluginsDir,
		filterRegistry: make(map[string]string),
	}
}

// SetProjectRoot sets the project root directory for plugin runtimes.
func (r *Registry) SetProjectRoot(root string) {
	r.projectRoot = root
}

// SetPluginsDirRel sets the config-relative plugins directory path
// used for filter source attribution (e.g. "plugins" or "tools/plugins").
func (r *Registry) SetPluginsDirRel(rel string) {
	r.pluginsDirRel = rel
}

// SetWASMCacheDir configures a persistent compilation cache directory
// for WASM modules. When set, compiled native code is reused across builds.
// Creates the cache eagerly so it can be shared across all WASM runtimes.
func (r *Registry) SetWASMCacheDir(dir string) {
	r.wasmCacheDir = dir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	cache, err := wazero.NewCompilationCacheWithDir(dir)
	if err != nil {
		return
	}
	r.wasmCache = cache
}

// supportedExtensions lists file extensions recognized as plugins.
var supportedExtensions = map[string]bool{
	".js":   true,
	".ts":   true,
	".wasm": true,
}

// DiscoverPlugins scans the plugins directory and loads plugins by file extension.
func (r *Registry) DiscoverPlugins() error {
	r.discoverErr = nil
	entries, err := os.ReadDir(r.pluginsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		// A plugins folder that exists but can't be read fails the build,
		// as a plugin that fails to load does (issue #1487).
		r.discoverErr = fmt.Errorf("reading plugins folder: %w", err)
		return r.discoverErr
	}

	var discovered []PluginInfo
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := filepath.Ext(entry.Name())
		if !supportedExtensions[ext] {
			continue
		}

		path := filepath.Join(r.pluginsDir, entry.Name())
		info, err := ClassifyPlugin(path)
		if err != nil {
			continue
		}
		discovered = append(discovered, *info)
	}

	// Sort by tier first, then alphabetically by name within each tier
	sort.Slice(discovered, func(i, j int) bool {
		if discovered[i].Tier != discovered[j].Tier {
			return discovered[i].Tier < discovered[j].Tier
		}
		return discovered[i].Name < discovered[j].Name
	})

	r.plugins = discovered
	return nil
}

// Plugins returns the list of discovered plugins after DiscoverPlugins is called.
func (r *Registry) Plugins() []PluginInfo {
	return r.plugins
}

// registerPlugin registers p's loaded runtime, and records p's file for its
// hooks, from the project root with forward slashes, such as
// "plugins/inject.js" (issue #1542).
func (r *Registry) registerPlugin(rt PluginFilterRuntime, p PluginInfo, hooks *HookRegistry) {
	file := p.Path
	if r.projectRoot != "" {
		if rel, err := filepath.Rel(r.projectRoot, file); err == nil {
			file = rel
		}
	}
	if r.runtimeFiles == nil {
		r.runtimeFiles = make(map[PluginFilterRuntime]string)
	}
	r.runtimeFiles[rt] = filepath.ToSlash(file)
	r.registerRuntime(rt, p.Name, hooks)
}

// ConflictWarnings returns any name conflict warnings produced during plugin loading.
func (r *Registry) ConflictWarnings() []string {
	return r.conflictWarns
}

// RegisterFilter records a filter registration and tracks name conflicts.
func (r *Registry) RegisterFilter(name, source string) {
	if existing, ok := r.filterRegistry[name]; ok {
		r.conflictWarns = append(r.conflictWarns,
			fmt.Sprintf("filter %q conflict: registered by %s and %s", name, existing, source))
	}
	r.filterRegistry[name] = source
}

// HasFilter reports whether a filter with the given name has been registered.
func (r *Registry) HasFilter(name string) bool {
	_, ok := r.filterRegistry[name]
	return ok
}

// Runtimes returns all loaded plugin runtimes for filter/shortcode bridging.
func (r *Registry) Runtimes() []PluginFilterRuntime {
	return r.runtimes
}

// RestartNodeRuntimes stops and restarts all Node bridge subprocesses so
// that ESM module caches are cleared. Called when onFileChanged returns
// restart: true — the plugin's import()ed dependencies have changed on
// disk and the Node process must re-import them (issue #1100).
func (r *Registry) RestartNodeRuntimes() error {
	var firstErr error
	for _, rt := range r.runtimes {
		if nr, ok := rt.(*NodeRuntime); ok {
			if err := nr.Restart(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// Close releases resources held by all loaded runtimes and any
// pre-initialized runtimes that were never consumed by LoadPlugins.
// Also clears global plugin source handlers to prevent stale closures
// from referencing stopped NodeBridge instances during dev server rebuilds.
func (r *Registry) Close() {
	for _, rt := range r.runtimes {
		closeRuntime(rt)
	}
	r.runtimes = nil
	r.runtimeNames = nil
	r.runtimeFiles = nil
	r.hookNames = nil
	for _, ip := range r.preInitialized {
		closeRuntime(ip.runtime)
	}
	r.preInitialized = nil
	if r.wasmCache != nil {
		r.wasmCache.Close(context.Background())
		r.wasmCache = nil
	}
	fetch.ResetPluginSources()
}

// ClassifyPlugin determines the tier and runtime for a plugin file based on
// its extension and (for .js/.ts files) whether it exports runtime: "node".
func ClassifyPlugin(path string) (*PluginInfo, error) {
	ext := filepath.Ext(path)
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, ext)

	switch ext {
	case ".wasm":
		return &PluginInfo{
			Path:    path,
			Name:    name,
			Tier:    TierInProcess,
			Runtime: RuntimeWASM,
		}, nil

	case ".js", ".ts":
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("reading plugin file %s: %w", path, err)
		}

		src := string(content)
		if hasNodeRuntimeExport(src) {
			return &PluginInfo{
				Path:    path,
				Name:    name,
				Tier:    TierNode,
				Runtime: RuntimeNode,
			}, nil
		}

		return &PluginInfo{
			Path:    path,
			Name:    name,
			Tier:    TierInProcess,
			Runtime: RuntimeQuickJS,
		}, nil

	default:
		return nil, fmt.Errorf("unsupported plugin extension %q", ext)
	}
}

// hasNodeRuntimeExport checks if JS/TS source declares runtime = "node".
// Scans line-by-line so that matches inside comments or string literals
// do not trigger a false positive.
func hasNodeRuntimeExport(src string) bool {
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if !strings.HasPrefix(trimmed, "export") {
			continue
		}
		if strings.Contains(trimmed, `runtime = "node"`) ||
			strings.Contains(trimmed, `runtime = 'node'`) ||
			strings.Contains(trimmed, `runtime: "node"`) ||
			strings.Contains(trimmed, `runtime: 'node'`) {
			return true
		}
	}
	return false
}

// registerRuntime registers a loaded runtime's filters and hooks, and appends
// it to the registry's runtime list. Shared by both loading paths.
func (r *Registry) registerRuntime(rt PluginFilterRuntime, pluginName string, hooks *HookRegistry) {
	for _, fname := range rt.RegisteredFilters() {
		source := r.pluginsDirRel
		if source == "" {
			source = filepath.Base(r.pluginsDir)
		}
		r.RegisterFilter(fname, filepath.Join(source, pluginName))
	}
	r.hookNames = append(r.hookNames, r.registerHooks(rt, pluginName, hooks, map[string]bool{}))
	if warner, ok := rt.(EvalWarner); ok {
		for _, w := range warner.EvalWarnings() {
			hooks.addWarning(fmt.Sprintf("plugin %s: %s", pluginName, w))
		}
	}
	if sr, ok := rt.(interface {
		RegisteredSources() []string
		CallSource(string, map[string]interface{}) (interface{}, error)
	}); ok {
		for _, name := range sr.RegisteredSources() {
			srcName := name
			fetch.RegisterPluginSource(srcName, func(config map[string]interface{}) (interface{}, error) {
				return sr.CallSource(srcName, config)
			})
		}
	}
	r.runtimes = append(r.runtimes, rt)
	r.runtimeNames = append(r.runtimeNames, pluginName)
}

// closeRuntime closes a runtime if it implements Close().
func closeRuntime(rt PluginFilterRuntime) {
	if c, ok := rt.(interface{ Close() }); ok {
		c.Close()
	}
}

// InitRuntimes concurrently initializes runtimes for all discovered plugins
// (Phase A). Runtimes are created and compiled but not evaluated — no filters
// or hooks are registered. Call LoadPlugins after to complete Phase B.
//
// QuickJS and WASM plugins run in goroutines (CPU-bound compilation).
// Node plugins are initialized sequentially on the calling goroutine
// because subprocess spawn is I/O-bound with side effects.
func (r *Registry) InitRuntimes() ([]PluginFilterRuntime, []string) {
	type result struct {
		idx    int
		plugin initializedPlugin
		err    error
	}

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		results []result
	)

	r.loadErrors = nil
	nodeAvailableErr := CheckNodeAvailable()

	for i, p := range r.plugins {
		if p.Runtime == RuntimeNode {
			if nodeAvailableErr != nil {
				mu.Lock()
				results = append(results, result{idx: i, err: nodeAvailableErr})
				mu.Unlock()
				continue
			}
			rt := NewNodeRuntime()
			if r.projectRoot != "" {
				rt.SetProjectRoot(r.projectRoot)
			}
			mu.Lock()
			results = append(results, result{idx: i, plugin: initializedPlugin{info: p, runtime: rt}})
			mu.Unlock()
			continue
		}

		wg.Add(1)
		go func(idx int, p PluginInfo) {
			defer wg.Done()
			var res result
			res.idx = idx

			switch p.Runtime {
			case RuntimeQuickJS:
				rt := NewQuickJSRuntime()
				if err := rt.Init(); err != nil {
					res.err = fmt.Errorf("init failed: %w", err)
				} else {
					res.plugin = initializedPlugin{info: p, runtime: rt}
				}
			case RuntimeWASM:
				rt := NewWASMRuntime()
				if r.wasmCache != nil {
					rt.SetCompilationCache(r.wasmCache)
				} else if r.wasmCacheDir != "" {
					rt.SetCacheDir(r.wasmCacheDir)
				}
				if err := rt.LoadModule(p.Path); err != nil {
					res.err = fmt.Errorf("load failed: %w", err)
				} else {
					res.plugin = initializedPlugin{info: p, runtime: rt}
				}
			}

			mu.Lock()
			results = append(results, res)
			mu.Unlock()
		}(i, p)
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool { return results[i].idx < results[j].idx })

	var runtimes []PluginFilterRuntime
	var warnings []string
	for _, ip := range r.preInitialized {
		closeRuntime(ip.runtime)
	}
	r.preInitialized = nil
	for _, res := range results {
		if res.err != nil {
			// Every plugin that failed to initialize is listed here, as
			// before (issue #401); LoadErrors also has the ones that fail
			// the build (issue #1468).
			if w := r.loadFailure(r.plugins[res.idx], res.err); w != "" {
				warnings = append(warnings, w)
			} else {
				warnings = append(warnings, r.loadErrors[len(r.loadErrors)-1].Error())
			}
			continue
		}
		if res.plugin.runtime != nil {
			runtimes = append(runtimes, res.plugin.runtime)
			r.preInitialized = append(r.preInitialized, res.plugin)
		}
	}
	r.phaseADone = true

	return runtimes, warnings
}

// LoadPlugins loads all discovered plugins into the given HookRegistry.
// If InitRuntimes was called first, uses pre-initialized runtimes (Phase B only).
// Otherwise initializes and evaluates sequentially (both phases).
// Returns warnings for plugins that fail to load (non-fatal).
func (r *Registry) LoadPlugins(hooks *HookRegistry) []string {
	if r.phaseADone {
		return r.loadPreInitialized(hooks)
	}
	return r.loadSequential(hooks)
}

// loadPreInitialized completes Phase B for runtimes that were pre-initialized
// by InitRuntimes: eval plugin source and register filters/hooks.
func (r *Registry) loadPreInitialized(hooks *HookRegistry) []string {
	var warnings []string
	for _, ip := range r.preInitialized {
		switch ip.info.Runtime {
		case RuntimeQuickJS:
			rt := ip.runtime.(*QuickJSRuntime)
			if err := evalQuickJS(rt, ip.info.Path); err != nil {
				closeRuntime(rt)
				if w := r.loadFailure(ip.info, fmt.Errorf("eval failed: %w", err)); w != "" {
					warnings = append(warnings, w)
				}
				continue
			}
			r.registerPlugin(rt, ip.info, hooks)
		case RuntimeWASM:
			r.registerPlugin(ip.runtime, ip.info, hooks)
		case RuntimeNode:
			rt := ip.runtime.(*NodeRuntime)
			if err := rt.EvalFile(ip.info.Path); err != nil {
				closeRuntime(rt)
				if w := r.loadFailure(ip.info, fmt.Errorf("eval failed: %w", err)); w != "" {
					warnings = append(warnings, w)
				}
				continue
			}
			r.registerPlugin(rt, ip.info, hooks)
		}
	}
	r.preInitialized = nil
	return warnings
}

// loadSequential initializes and evaluates all plugins sequentially (both phases).
func (r *Registry) loadSequential(hooks *HookRegistry) []string {
	var warnings []string
	r.loadErrors = nil
	fail := func(p PluginInfo, err error) {
		if w := r.loadFailure(p, err); w != "" {
			warnings = append(warnings, w)
		}
	}
	nodeAvailableErr := CheckNodeAvailable()
	for _, p := range r.plugins {
		switch p.Runtime {
		case RuntimeQuickJS:
			rt := NewQuickJSRuntime()
			if err := rt.Init(); err != nil {
				fail(p, fmt.Errorf("init failed: %w", err))
				continue
			}
			if err := evalQuickJS(rt, p.Path); err != nil {
				closeRuntime(rt)
				fail(p, fmt.Errorf("eval failed: %w", err))
				continue
			}
			r.registerPlugin(rt, p, hooks)
		case RuntimeWASM:
			rt := NewWASMRuntime()
			if r.wasmCache != nil {
				rt.SetCompilationCache(r.wasmCache)
			} else if r.wasmCacheDir != "" {
				rt.SetCacheDir(r.wasmCacheDir)
			}
			if err := rt.LoadModule(p.Path); err != nil {
				fail(p, fmt.Errorf("load failed: %w", err))
				continue
			}
			r.registerPlugin(rt, p, hooks)
		case RuntimeNode:
			if nodeAvailableErr != nil {
				fail(p, nodeAvailableErr)
				continue
			}
			rt := NewNodeRuntime()
			if r.projectRoot != "" {
				rt.SetProjectRoot(r.projectRoot)
			}
			if err := rt.EvalFile(p.Path); err != nil {
				closeRuntime(rt)
				fail(p, fmt.Errorf("eval failed: %w", err))
				continue
			}
			r.registerPlugin(rt, p, hooks)
		}
	}
	return warnings
}

// evalQuickJS evaluates a plugin file in rt, and returns errNoDefaultExport
// when its module has no default export: it isn't a plugin
// (issue #1468).
func evalQuickJS(rt *QuickJSRuntime, path string) error {
	if err := rt.EvalFile(path); err != nil {
		return err
	}
	if !rt.HasDefaultExport() {
		return fmt.Errorf("%s: %w", filepath.Base(path), errNoDefaultExport)
	}
	return nil
}

// LoadErrors returns the plugins that failed to load in the last
// InitRuntimes and LoadPlugins, one error each, naming the file and why
// (issue #1468). A plugins folder the last DiscoverPlugins couldn't read
// comes first (issue #1487). A build fails on any of them.
func (r *Registry) LoadErrors() []error {
	var errs []error
	if r.discoverErr != nil {
		errs = append(errs, r.discoverErr)
	}
	return append(errs, r.loadErrors...)
}

// loadFailure records a file in plugins/ that failed to load, and returns
// a warning when the file isn't a plugin (issue #1468). A plugin's failure
// goes to LoadErrors. Two kinds of file aren't plugins, so they stay a
// warning: a .js or .ts file whose module has no default export, such as a
// helper a Node plugin imports, and valid WebAssembly with no alloc export.
// The runtime decides both; a file that doesn't parse counts as a plugin.
// Both warnings name the file.
func (r *Registry) loadFailure(p PluginInfo, err error) string {
	base := filepath.Base(p.Path)
	switch {
	case errors.Is(err, errMissingAlloc):
		return fmt.Sprintf("plugin %s: not loaded: %v", base, err)
	case errors.Is(err, errNoDefaultExport):
		return fmt.Sprintf("plugin %s: not loaded, it has no default export "+
			"(move a helper file into a subfolder of plugins/)", base)
	}
	r.loadErrors = append(r.loadErrors, fmt.Errorf("plugin %s: %w", base, err))
	return ""
}

// CheckNodeAvailable verifies that the `node` binary is available in PATH.
func CheckNodeAvailable() error {
	_, err := exec.LookPath("node")
	if err != nil {
		return fmt.Errorf("node not found in PATH: Tier 3 plugins require Node.js")
	}
	return nil
}

// registerHooks wires rt's hooks into hooks, each name once, skipping the
// names in done, and returns done with the names it added.
func (r *Registry) registerHooks(rt PluginFilterRuntime, pluginName string, hooks *HookRegistry, done map[string]bool) map[string]bool {
	file := r.runtimeFiles[rt]
	if caller, ok := rt.(interface {
		CallHook(string, interface{}) (interface{}, error)
	}); ok {
		batcher, hasBatch := rt.(interface {
			BatchCallHook(string, []interface{}, func(int)) ([]interface{}, error)
		})

		if hd, ok := rt.(HookDetailer); ok {
			for _, reg := range hd.RegisteredHookDetails() {
				name := reg.Name
				if done[name] {
					continue
				}
				done[name] = true
				singleFn := func(ctx context.Context, payload interface{}) (interface{}, error) {
					return caller.CallHook(name, payload)
				}
				if reg.Scope != nil {
					// Own copy, as RegisterWithOptions took the scope by value:
					// the hook must not alias the runtime's registration.
					scope := *reg.Scope
					if err := ValidateScope(HookName(name), scope); err != nil {
						hooks.addWarning(fmt.Sprintf("plugin %s: hook %s: %v", pluginName, name, err))
					}
					if hasBatch {
						batchFn := func(ctx context.Context, payloads []interface{}, onProgress BatchProgressFunc) ([]interface{}, error) {
							var itemCb func(int)
							if onProgress != nil {
								itemCb = func(completed int) { onProgress(completed, len(payloads)) }
							}
							return batcher.BatchCallHook(name, payloads, itemCb)
						}
						hooks.RegisterSourced(HookName(name), pluginName, file, singleFn, batchFn, &scope, reg.Priority)
					} else {
						hooks.RegisterSourced(HookName(name), pluginName, file, singleFn, nil, &scope, reg.Priority)
					}
				} else {
					if hasBatch {
						batchFn := func(ctx context.Context, payloads []interface{}, onProgress BatchProgressFunc) ([]interface{}, error) {
							var itemCb func(int)
							if onProgress != nil {
								itemCb = func(completed int) { onProgress(completed, len(payloads)) }
							}
							return batcher.BatchCallHook(name, payloads, itemCb)
						}
						hooks.RegisterSourced(HookName(name), pluginName, file, singleFn, batchFn, nil, reg.Priority)
					} else {
						hooks.RegisterSourced(HookName(name), pluginName, file, singleFn, nil, nil, reg.Priority)
					}
				}
			}
		} else {
			for _, hookName := range rt.RegisteredHooks() {
				name := hookName
				if done[name] {
					continue
				}
				done[name] = true
				singleFn := func(ctx context.Context, payload interface{}) (interface{}, error) {
					return caller.CallHook(name, payload)
				}
				if hasBatch {
					batchFn := func(ctx context.Context, payloads []interface{}, onProgress BatchProgressFunc) ([]interface{}, error) {
						var itemCb func(int)
						if onProgress != nil {
							itemCb = func(completed int) { onProgress(completed, len(payloads)) }
						}
						return batcher.BatchCallHook(name, payloads, itemCb)
					}
					hooks.RegisterSourced(HookName(name), pluginName, file, singleFn, batchFn, nil, 50)
				} else {
					hooks.RegisterSourced(HookName(name), pluginName, file, singleFn, nil, nil, 50)
				}
			}
		}
	}
	return done
}

// AddDevStartRegistrations wires in what the plugins registered inside
// onDevServerStart, which runs after they load: hooks for every runtime,
// and for a Node plugin, its filters, shortcodes and hooks, which it reports
// only when asked. alloy dev calls it after onDevServerStart, at startup and
// after a reload (issue #1474).
func (r *Registry) AddDevStartRegistrations(hooks *HookRegistry) {
	for i, rt := range r.runtimes {
		if nr, ok := rt.(*NodeRuntime); ok {
			if err := nr.RefreshRegistrations(); err != nil {
				hooks.addWarning(fmt.Sprintf("plugin %s: reading registrations after onDevServerStart: %v", r.runtimeNames[i], err))
				continue
			}
		}
		r.hookNames[i] = r.registerHooks(rt, r.runtimeNames[i], hooks, r.hookNames[i])
	}
}
