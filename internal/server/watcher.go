package server

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/fileutil"
	"github.com/zeroedin/alloy/internal/i18n"
	"github.com/zeroedin/alloy/internal/static"
)

// ChangeType classifies a file change to determine rebuild scope.
type ChangeType int

const (
	// ContentChange means a file in content/ was modified.
	ContentChange ChangeType = iota + 1
	// LayoutChange means a file in layouts/ was modified.
	LayoutChange
	// DataChange means a file in data/ was modified. A _data.yaml sits in
	// the content directory, so it is a ContentChange.
	DataChange
	// AssetChange means a file in assets/ was modified.
	AssetChange
	// StaticChange means a file in static/ was modified.
	StaticChange
	// ComponentChange means a component source file was modified.
	ComponentChange
	// PassthroughChange means a file in a passthrough from: directory was modified.
	PassthroughChange
	// PluginChange means a file in the plugins directory was modified.
	PluginChange
)

// ChangeEvent represents a single file change detected by the watcher.
type ChangeEvent struct {
	Path       string
	ChangeType ChangeType
	IsRemove   bool
}

// RebuildScope indicates whether to do an incremental or full rebuild.
type RebuildScope int

const (
	// RebuildIncremental means only affected pages are rebuilt.
	RebuildIncremental RebuildScope = iota + 1
	// RebuildFull means all pages are rebuilt (triggered by bulk changes, config, etc.).
	RebuildFull
	// RebuildPipeline means the change requires running the pipeline (content, layouts, data).
	RebuildPipeline
	// RebuildRecopy means the change only requires recopying files (static, assets, passthrough).
	RebuildRecopy
)

// structureDir returns a config directory or falls back to the default name.
func structureDir(configured, fallback string) string {
	if configured != "" {
		return strings.TrimRight(configured, "/\\")
	}
	return fallback
}

// WatchDirs returns the list of directories to watch for file changes,
// derived from the project config. Always includes content/, layouts/,
// data/, assets/, static/. Adds component source dirs when SSR is configured.
func WatchDirs(cfg *config.Config) []string {
	dirs := []string{
		structureDir(cfg.Structure.Content, "content"),
		structureDir(cfg.Structure.Layouts, "layouts"),
		structureDir(cfg.Structure.Data, "data"),
		structureDir(cfg.Structure.Assets, "assets"),
		structureDir(cfg.Structure.Static, "static"),
		structureDir(cfg.Structure.Plugins, "plugins"),
	}
	if cfg.SSR != nil {
		dirs = append(dirs, structureDir(cfg.Structure.Components, "components"))
	}
	for _, pt := range cfg.Passthrough {
		if static.ContainsGlobChars(pt.From) {
			dirs = append(dirs, static.GlobRoot(pt.From))
		} else {
			dirs = append(dirs, pt.From)
		}
	}
	for _, w := range cfg.Watch {
		if static.ContainsGlobChars(w.From) {
			dirs = append(dirs, static.GlobRoot(w.From))
		} else {
			dirs = append(dirs, w.From)
		}
	}
	return dirs
}

// ClassifyChange determines the ChangeType for a modified file path
// based on which watched directory it falls under. How that directory is
// written doesn't matter: vendor, vendor/, ./vendor and ../vendor all count
// (issue #1782).
func ClassifyChange(path string, cfg *config.Config) ChangeType {
	_, inProject := relIn(path, ".", cfg.ProjectRoot)
	// A folder can have the whole project in it, as that of "*.txt" does. The
	// other folders are in it too, so it doesn't count for the project's files.
	isIn := func(dir string) bool {
		_, ok := relIn(path, dir, cfg.ProjectRoot)
		_, hasProject := relIn(".", dir, cfg.ProjectRoot)
		return ok && !(hasProject && inProject)
	}
	switch {
	case isIn(structureDir(cfg.Structure.Content, "content")):
		return ContentChange
	case isIn(structureDir(cfg.Structure.Layouts, "layouts")):
		return LayoutChange
	case isIn(structureDir(cfg.Structure.Data, "data")):
		return DataChange
	case isIn(structureDir(cfg.Structure.Assets, "assets")):
		return AssetChange
	case isIn(structureDir(cfg.Structure.Static, "static")):
		return StaticChange
	case isIn(structureDir(cfg.Structure.Components, "components")):
		return ComponentChange
	case isIn(structureDir(cfg.Structure.Plugins, "plugins")):
		return PluginChange
	}
	for _, w := range cfg.Watch {
		if !isIn(static.GlobRoot(w.From)) {
			continue
		}
		switch w.Type {
		case "content":
			return ContentChange
		case "layout":
			return LayoutChange
		case "data":
			return DataChange
		}
	}
	if len(PassthroughOutputs(path, cfg)) > 0 {
		return PassthroughChange
	}
	// A file that an entry leaves out doesn't rebuild the site either: a plugin
	// can write one there in each build, such as a source map in dist/ with
	// "dist/*.css".
	for _, pt := range cfg.Passthrough {
		if isIn(static.GlobRoot(pt.From)) {
			return PassthroughChange
		}
	}
	return ContentChange
}

// relIn returns path as seen from dir, "." for dir itself, and whether it's in
// there. Both are from the project's folder, unless they're absolute.
func relIn(path, dir, projectRoot string) (string, bool) {
	rel, err := filepath.Rel(resolve(dir, projectRoot), resolve(path, projectRoot))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func resolve(path, projectRoot string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(projectRoot, path)
}

// RebuildScopeForChangeType returns the rebuild scope for a given change type.
func RebuildScopeForChangeType(ct ChangeType) RebuildScope {
	switch ct {
	case StaticChange, AssetChange, PassthroughChange:
		return RebuildRecopy
	default:
		return RebuildPipeline
	}
}

// CopyOutputs returns each output path that a build copies the file at path to:
// one for a file in static/ or assets/, those of contentOutputs, and those of
// PassthroughOutputs. An HTML file in content/ that isn't copied now can have
// been before: gone is where its copy was then.
func CopyOutputs(path string, cfg *config.Config) (outputs, gone []string) {
	for _, dir := range []string{
		structureDir(cfg.Structure.Assets, "assets"),
		structureDir(cfg.Structure.Static, "static"),
	} {
		if rel, ok := relIn(path, dir, cfg.ProjectRoot); ok && rel != "." {
			outputs = append(outputs, filepath.Join(OutputDir(cfg), rel))
		}
	}
	if content.IsCopied(resolve(path, cfg.ProjectRoot), cfg.Content.Formats) {
		outputs = append(outputs, contentOutputs(path, cfg)...)
	} else if filepath.Ext(path) == ".html" {
		gone = contentOutputs(path, cfg)
	}
	return append(outputs, PassthroughOutputs(path, cfg)...), gone
}

// contentOutputs returns where a build copies a file in content/ that isn't a
// page (issue #1825). With languages, it's in the folder of one, and goes where
// that language's pages go.
func contentOutputs(path string, cfg *config.Config) []string {
	dir := structureDir(cfg.Structure.Content, "content")
	langs, err := i18n.SiteLanguages(cfg, resolve(dir, cfg.ProjectRoot))
	if err != nil {
		return nil // the build reports it
	}
	if langs == nil {
		langs = []i18n.LanguageContext{{Root: true}}
	}
	var outputs []string
	for _, lc := range langs {
		rel, ok := relIn(path, filepath.Join(dir, lc.Code), cfg.ProjectRoot)
		if ok && rel != "." {
			outputs = append(outputs, filepath.Join(OutputDir(cfg), i18n.OutputPrefix(lc.Code, lc.Root), rel))
		}
	}
	return outputs
}

// PassthroughOutputs returns the output path of a changed passthrough file for
// each entry that takes it, as in a build (issue #1761). Two entries can give
// the same path: it's there once.
func PassthroughOutputs(path string, cfg *config.Config) []string {
	var outputs []string
	for _, pt := range static.FilterManagedMappings(cfg.Passthrough, cfg.ProjectRoot, static.ManagedDirs(cfg)) {
		rel, ok := passthroughRel(path, pt, cfg.ProjectRoot)
		if !ok {
			continue
		}
		if output := filepath.Join(OutputDir(cfg), pt.To, rel); !slices.Contains(outputs, output) {
			outputs = append(outputs, output)
		}
	}
	return outputs
}

// OutputDir returns the output directory as the config has it.
func OutputDir(cfg *config.Config) string {
	if cfg.Build.Output == "" {
		return "_site"
	}
	return cfg.Build.Output
}

// UnwatchedDirs returns the folders that Alloy writes to: the output directory
// and .alloy. A passthrough entry can have them in its "from", such as "." or
// "*.txt". A change in them would start a rebuild, which writes them again
// (issue #1782).
func UnwatchedDirs(cfg *config.Config) []string {
	return []string{OutputDir(cfg), ".alloy"}
}

// passthroughRel returns where the file at path goes in the "to" of a
// passthrough entry, and whether the entry takes it. A build stops on a
// pattern that isn't valid; here, its entry takes no file.
func passthroughRel(path string, pt config.PassthroughMapping, projectRoot string) (string, bool) {
	// Without a pattern in "from", its root is all of it.
	from, root := resolve(pt.From, projectRoot), resolve(static.GlobRoot(pt.From), projectRoot)
	rel, ok := relIn(path, root, projectRoot)
	if !ok {
		return "", false
	}

	exclude := fileutil.NormalizeExcludePatterns(pt.Exclude)
	excluded := func(p string) bool {
		matched, err := fileutil.MatchExcludeNormalized(exclude, p)
		return matched || err != nil
	}
	if static.ContainsGlobChars(pt.From) {
		pattern, err := filepath.Rel(root, from)
		if err != nil {
			return "", false
		}
		matched, err := doublestar.Match(filepath.ToSlash(pattern), filepath.ToSlash(rel))
		return rel, err == nil && matched && !excluded(rel)
	}
	if rel == "." { // the entry is for this one file, and "to" is its new path
		return "", !excluded(filepath.Base(from))
	}
	// A build leaves out a folder that matches with all that's in it, so the
	// folders above the file count too (issue #1673).
	for p := rel; p != "."; p = filepath.Dir(p) {
		if excluded(p) {
			return "", false
		}
	}
	return rel, true
}

// ReloadMessage returns the JSON message sent to the browser via WebSocket
// to trigger a full page reload.
func ReloadMessage() []byte {
	msg, _ := jsonCodec.Marshal(map[string]string{"type": "reload"})
	return msg
}

// Debouncer collects rapid file change events and fires a single callback
// after a quiet period (default 50ms). If the number of events within a
// single debounce window exceeds the bulk threshold, it signals a full
// rebuild instead of incremental.
type Debouncer struct {
	interval      time.Duration
	bulkThreshold int
}

// NewDebouncer creates a debouncer with the given quiet interval and bulk
// change threshold.
func NewDebouncer(interval time.Duration, bulkThreshold int) *Debouncer {
	return &Debouncer{
		interval:      interval,
		bulkThreshold: bulkThreshold,
	}
}

// Debounce accepts a stream of change events and calls onRebuild once after
// the quiet interval elapses. Returns the accumulated events and the
// recommended rebuild scope (incremental vs full).
func (d *Debouncer) Debounce(events []ChangeEvent) ([]ChangeEvent, RebuildScope) {
	if len(events) > d.bulkThreshold {
		return events, RebuildFull
	}
	return events, RebuildIncremental
}
