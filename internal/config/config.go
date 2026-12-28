package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/fileutil"
	"gopkg.in/yaml.v3"
)

// Config represents the full alloy.config.yaml structure.
type Config struct {
	ProjectRoot   string                       `yaml:"-" toml:"-" json:"-"` // set by Load; directory containing the config file
	File          string                       `yaml:"-" toml:"-" json:"-"` // set by Load; the config file's absolute path
	Title         string                       `yaml:"title" toml:"title" json:"title"`
	BaseURL       string                       `yaml:"baseURL" toml:"baseURL" json:"baseURL"`
	Language      string                       `yaml:"language" toml:"language" json:"language"`
	Dev           bool                         `yaml:"-" toml:"-" json:"-"` // CLI-only: alloy dev, with or without drafts
	Verbose       bool                         `yaml:"-" toml:"-" json:"-"` // CLI-only, set via MergeFlags
	Quiet         bool                         `yaml:"-" toml:"-" json:"-"` // CLI-only, set via MergeFlags
	Refetch       bool                         `yaml:"-" toml:"-" json:"-"` // CLI-only: --refetch bypasses fetch cache
	IncludeDrafts bool                         `yaml:"-" toml:"-" json:"-"` // CLI-only: dev server includes drafts
	Datetime      time.Time                    `yaml:"-" toml:"-" json:"-"` // CLI-only: alloy dev --datetime; zero means the current time
	Data          DataConfig                   `yaml:"data" toml:"data" json:"data"`
	Build         BuildConfig                  `yaml:"build" toml:"build" json:"build"`
	Content       ContentConfig                `yaml:"content" toml:"content" json:"content"`
	Plugins       PluginsConfig                `yaml:"plugins" toml:"plugins" json:"plugins"`
	Taxonomies    map[string]*TaxonomyConfig   `yaml:"taxonomies" toml:"taxonomies" json:"taxonomies"`
	Pagination    PaginationConfig             `yaml:"pagination" toml:"pagination" json:"pagination"`
	Passthrough   []PassthroughMapping         `yaml:"passthrough" toml:"passthrough" json:"passthrough"`
	Watch         []WatchMapping               `yaml:"watch" toml:"watch" json:"watch"`
	Sources       map[string]*SourceConfig     `yaml:"sources" toml:"sources" json:"sources"`
	Sitemap       SitemapConfig                `yaml:"sitemap" toml:"sitemap" json:"sitemap"`
	Links         LinksConfig                  `yaml:"links" toml:"links" json:"links"`
	Structure     StructureConfig              `yaml:"structure" toml:"structure" json:"structure"`
	Languages     map[string]*LanguageConfig   `yaml:"languages" toml:"languages" json:"languages"`
	Collections   map[string]*CollectionConfig `yaml:"collections" toml:"collections" json:"collections"`
	SSR           *SSRConfig                   `yaml:"ssr" toml:"ssr" json:"ssr"`
	UpdateCheck   *bool                        `yaml:"updateCheck" toml:"updateCheck" json:"updateCheck"`
	// Timezone is the IANA zone dates without an offset are read in, and
	// every date is shown in (issue #1553). Empty means UTC.
	Timezone string `yaml:"timezone" toml:"timezone" json:"timezone"`

	// original is what the site's own config has for the settings an onConfig
	// hook can change, nil when none ran in the last build (issue #1640).
	original *hookSettings
}

// hookSettings are the settings an onConfig hook can change.
type hookSettings struct {
	build       BuildConfig
	structure   StructureConfig
	passthrough []PassthroughMapping
	plugins     PluginsConfig
}

// KeepOriginal remembers the settings an onConfig hook can change, just before
// the hooks run, for RestoreOriginal.
func (c *Config) KeepOriginal() {
	c.original = &hookSettings{c.Build, c.Structure, c.Passthrough, c.Plugins}
}

// RestoreOriginal undoes what onConfig hooks changed in the last build.
func (c *Config) RestoreOriginal() {
	if c.original != nil {
		c.Build, c.Structure, c.Passthrough, c.Plugins = c.original.build, c.original.structure, c.original.passthrough, c.original.plugins
		c.original = nil
	}
}

// TimezoneLocation returns the zone Timezone names: UTC when it's empty.
// An unknown name is an error naming the key and the value.
func (c *Config) TimezoneLocation() (*time.Location, error) {
	if c.Timezone == "" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return nil, fmt.Errorf("timezone: unknown time zone %q", c.Timezone)
	}
	return loc, nil
}

// UpdateCheckValue returns the effective UpdateCheck setting.
// nil (omitted) defaults to false — no outbound network request
// without explicit opt-in. Only explicit true enables update checking.
// This is the inverse of other *bool config fields (which default to true).
func (c *Config) UpdateCheckValue() bool {
	return c.UpdateCheck != nil && *c.UpdateCheck
}

// BuildConfig holds output directory and clean settings.
type BuildConfig struct {
	Output string `yaml:"output" toml:"output" json:"output"`
	Clean  *bool  `yaml:"clean" toml:"clean" json:"clean"`
}

// CleanValue returns the effective Clean setting.
// nil (omitted) defaults to true; only explicit false disables.
func (b *BuildConfig) CleanValue() bool {
	return b.Clean == nil || *b.Clean
}

// DataConfig holds external data file mappings.
// Files maps a data key to a file path relative to the project root.
type DataConfig struct {
	Files map[string]string `yaml:"files" toml:"files" json:"files"`
}

// StructureConfig holds custom directory paths for project structure.
// All paths are relative to project root. When not specified, defaults apply.
type StructureConfig struct {
	Content    string `yaml:"content" toml:"content" json:"content"`          // default: "content"
	Layouts    string `yaml:"layouts" toml:"layouts" json:"layouts"`          // default: "layouts"
	Assets     string `yaml:"assets" toml:"assets" json:"assets"`             // default: "assets"
	Static     string `yaml:"static" toml:"static" json:"static"`             // default: "static"
	Data       string `yaml:"data" toml:"data" json:"data"`                   // default: "data"
	Plugins    string `yaml:"plugins" toml:"plugins" json:"plugins"`          // default: "plugins"
	Components string `yaml:"components" toml:"components" json:"components"` // default: "components"
}

// ContentConfig holds content format and Markdown settings.
type ContentConfig struct {
	Formats  []string       `yaml:"formats" toml:"formats" json:"formats"`
	Markdown MarkdownConfig `yaml:"markdown" toml:"markdown" json:"markdown"`
}

// MarkdownConfig holds goldmark options and Alloy-level markdown settings.
// TOC uses *bool so ApplyDefaults can distinguish "not set" (nil → true)
// from "explicitly false".
type MarkdownConfig struct {
	TOC      *bool          `yaml:"toc" toml:"toc" json:"toc"`
	Goldmark GoldmarkConfig `yaml:"goldmark" toml:"goldmark" json:"goldmark"`
}

// TOCValue returns the effective TOC setting.
// nil (omitted) defaults to true; only explicit false disables.
func (m *MarkdownConfig) TOCValue() bool {
	return m.TOC == nil || *m.TOC
}

// GoldmarkConfig holds goldmark-specific options.
// Boolean fields that default to true use *bool so ApplyDefaults
// can distinguish "not set" (nil → true) from "explicitly false".
type GoldmarkConfig struct {
	Unsafe         *bool `yaml:"unsafe" toml:"unsafe" json:"unsafe"`
	Typographer    bool  `yaml:"typographer" toml:"typographer" json:"typographer"`
	TemplateTags   *bool `yaml:"templateTags" toml:"templateTags" json:"templateTags"`
	AutoHeadingID  *bool `yaml:"autoHeadingID" toml:"autoHeadingID" json:"autoHeadingID"`
	CustomElements *bool `yaml:"customElements" toml:"customElements" json:"customElements"`
}

// UnsafeValue returns the effective Unsafe setting.
// nil (omitted) defaults to true; only explicit false disables.
func (g *GoldmarkConfig) UnsafeValue() bool {
	return g.Unsafe == nil || *g.Unsafe
}

// TemplateTagsValue returns the effective TemplateTags setting.
// nil (omitted) defaults to true; only explicit false disables.
func (g *GoldmarkConfig) TemplateTagsValue() bool {
	return g.TemplateTags == nil || *g.TemplateTags
}

// AutoHeadingIDValue returns the effective AutoHeadingID setting.
// nil (omitted) defaults to true; only explicit false disables.
func (g *GoldmarkConfig) AutoHeadingIDValue() bool {
	return g.AutoHeadingID == nil || *g.AutoHeadingID
}

// CustomElementsValue returns the effective CustomElements setting.
// nil (omitted) defaults to true; only explicit false disables.
func (g *GoldmarkConfig) CustomElementsValue() bool {
	return g.CustomElements == nil || *g.CustomElements
}

// PluginsConfig holds plugin system settings.
type PluginsConfig struct {
	Node    bool        `yaml:"node" toml:"node" json:"node"`
	Timeout int         `yaml:"timeout" toml:"timeout" json:"timeout"`
	Workers interface{} `yaml:"workers" toml:"workers" json:"workers"` // "auto" (default) or int
}

// TaxonomyConfig holds per-taxonomy settings.
type TaxonomyConfig struct {
	Permalink string `yaml:"permalink" toml:"permalink" json:"permalink"`
	Layout    string `yaml:"layout" toml:"layout" json:"layout"`
	Render    *bool  `yaml:"render" toml:"render" json:"render"`
}

// ShouldRender returns whether taxonomy pages should be generated.
// nil (omitted) and true both mean render; only explicit false suppresses.
func (tc *TaxonomyConfig) ShouldRender() bool {
	return tc.Render == nil || *tc.Render
}

// PaginationConfig holds pagination path settings.
type PaginationConfig struct {
	Path string `yaml:"path" toml:"path" json:"path"`
}

// PassthroughMapping maps an external path (directory, file, or glob pattern) to an output path.
type PassthroughMapping struct {
	From    string   `yaml:"from" toml:"from" json:"from"`
	To      string   `yaml:"to" toml:"to" json:"to"`
	Exclude []string `yaml:"exclude" toml:"exclude" json:"exclude"`
}

// WatchMapping registers an external directory for pipeline-triggering
// file watching during serve mode.
type WatchMapping struct {
	From string `yaml:"from" toml:"from" json:"from"`
	Type string `yaml:"type" toml:"type" json:"type"`
}

// SourceConfig holds external data source settings.
type SourceConfig struct {
	Type     string            `yaml:"type" toml:"type" json:"type"`
	URL      string            `yaml:"url" toml:"url" json:"url"`
	Endpoint string            `yaml:"endpoint" toml:"endpoint" json:"endpoint"`
	Query    string            `yaml:"query" toml:"query" json:"query"`
	Headers  map[string]string `yaml:"headers" toml:"headers" json:"headers"` // rest and graphql only, as written: ${NAME}, never its value (issue #1559)
	Plugin   string            `yaml:"plugin" toml:"plugin" json:"plugin"`
	Cache    int               `yaml:"cache" toml:"cache" json:"cache"`
	As       string            `yaml:"as" toml:"as" json:"as"`
}

// SitemapConfig holds sitemap generation settings.
type SitemapConfig struct {
	Enabled    bool    `yaml:"-" toml:"-" json:"-"`
	enabledSet bool    // true when Enabled was explicitly set (by UnmarshalYAML or caller)
	ChangeFreq string  `yaml:"changefreq" toml:"changefreq" json:"changefreq"`
	Priority   float64 `yaml:"priority" toml:"priority" json:"priority"`
}

// LinksConfig controls the check for broken links within the site
// (issue #1561).
type LinksConfig struct {
	// Ignore lists the start of paths that the host serves itself, such as
	// "/api/". Links to them aren't checked.
	Ignore []string `yaml:"ignore" toml:"ignore" json:"ignore"`
	// FailOnBroken makes a broken link fail alloy build and alloy serve.
	FailOnBroken bool `yaml:"failOnBroken" toml:"failOnBroken" json:"failOnBroken"`
}

// UnmarshalYAML accepts both `sitemap: false` (boolean) and
// `sitemap: {changefreq: ..., priority: ...}` (object) forms.
func (s *SitemapConfig) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var boolVal bool
	if err := unmarshal(&boolVal); err == nil {
		s.Enabled = boolVal
		s.enabledSet = true
		return nil
	}
	type plain SitemapConfig
	var p plain
	if err := unmarshal(&p); err != nil {
		return err
	}
	*s = SitemapConfig(p)
	s.Enabled = true
	s.enabledSet = true
	return nil
}

// LanguageConfig holds per-language settings for i18n.
type LanguageConfig struct {
	Title   string            `yaml:"title" toml:"title" json:"title"`
	Weight  int               `yaml:"weight" toml:"weight" json:"weight"`
	Root    bool              `yaml:"root" toml:"root" json:"root"`
	Strings map[string]string `yaml:"strings" toml:"strings" json:"strings"`
}

// CollectionConfig holds per-collection sort settings.
type CollectionConfig struct {
	SortBy string `yaml:"sortBy" toml:"sortBy" json:"sortBy"`
	Order  string `yaml:"order" toml:"order" json:"order"`
}

// SSRConfig holds SSR engine settings.
type SSRConfig struct {
	Command string `yaml:"command" toml:"command" json:"command"`
	Mode    string `yaml:"mode" toml:"mode" json:"mode"`
	Timeout string `yaml:"timeout" toml:"timeout" json:"timeout"`
}

// Load reads and parses a config file at the given path.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	// The error keeps the line, where the parser gives it (issue #1542).
	parseError := func(format string, err error) error {
		return &builderr.Error{
			Line: builderr.LineOf(err, b),
			Err:  fmt.Errorf("parsing config %s: %w", format, err),
		}
	}

	cfg := &Config{}
	ext := strings.ToLower(filepath.Ext(path))

	switch ext {
	case ".yaml", ".yml":
		if err := yaml.Unmarshal(b, cfg); err != nil {
			return nil, parseError("YAML", err)
		}
	case ".toml":
		if err := unmarshalConfig(toml.Unmarshal, b, cfg); err != nil {
			return nil, parseError("TOML", err)
		}
	case ".json":
		if err := unmarshalConfig(jsonCodec.Unmarshal, b, cfg); err != nil {
			return nil, parseError("JSON", err)
		}
	default:
		return nil, fmt.Errorf("unsupported config file format: %s", ext)
	}

	absPath, err := filepath.Abs(path)
	if err == nil {
		cfg.ProjectRoot = filepath.Dir(absPath)
		cfg.File = absPath
	}

	return cfg, nil
}

// unmarshalConfig reads a TOML or JSON config into cfg. sitemap can be a
// boolean there too, which SitemapConfig.UnmarshalYAML does for YAML. Methods
// like it for these formats would lose the line of a wrong value in the object
// (issue #1688).
func unmarshalConfig(unmarshal func([]byte, interface{}) error, b []byte, cfg *Config) error {
	var form struct {
		Sitemap interface{} `toml:"sitemap" json:"sitemap"`
	}
	if err := unmarshal(b, &form); err != nil {
		return err
	}
	enabled, isBool := form.Sitemap.(bool)
	if !isBool {
		return unmarshal(b, cfg)
	}
	file := struct {
		*Config
		Sitemap bool `toml:"sitemap" json:"sitemap"` // in place of Config's
	}{Config: cfg}
	if err := unmarshal(b, &file); err != nil {
		return err
	}
	cfg.Sitemap.Enabled, cfg.Sitemap.enabledSet = enabled, true
	return nil
}

// LoadWithDefaults loads a config file and applies default values.
func LoadWithDefaults(path string) (*Config, error) {
	cfg, err := Load(path)
	if err != nil {
		return nil, err
	}
	ApplyDefaults(cfg)
	return cfg, nil
}

// ApplyDefaults sets default values on a Config struct.
// Exported so that callers (e.g. pipeline.Build) that receive a Config
// without going through LoadWithDefaults can still apply canonical defaults.
func ApplyDefaults(cfg *Config) {
	if cfg.Build.Output == "" {
		cfg.Build.Output = "_site"
	}
	if len(cfg.Content.Formats) == 0 {
		cfg.Content.Formats = []string{"md", "html"}
	}
	// Unsafe, TemplateTags, and AutoHeadingID default to true via *bool
	// nil semantics — no overwrite needed here.
	if cfg.Pagination.Path == "" {
		cfg.Pagination.Path = "page"
	}
	if cfg.Plugins.Timeout == 0 {
		cfg.Plugins.Timeout = 5000
	}
	if cfg.Plugins.Workers == nil {
		cfg.Plugins.Workers = "auto"
	}
	if cfg.Language == "" {
		cfg.Language = "en"
	}
	// Build.Clean defaults to true via *bool (nil = true)
	if cfg.Structure.Content == "" {
		cfg.Structure.Content = "content"
	}
	if cfg.Structure.Layouts == "" {
		cfg.Structure.Layouts = "layouts"
	}
	if cfg.Structure.Assets == "" {
		cfg.Structure.Assets = "assets"
	}
	if cfg.Structure.Static == "" {
		cfg.Structure.Static = "static"
	}
	if cfg.Structure.Data == "" {
		cfg.Structure.Data = "data"
	}
	if cfg.Structure.Plugins == "" {
		cfg.Structure.Plugins = "plugins"
	}
	if cfg.Structure.Components == "" {
		cfg.Structure.Components = "components"
	}
	if !cfg.Sitemap.enabledSet {
		cfg.Sitemap.Enabled = true
	}
	// Replace nil TaxonomyConfig entries with zero-value structs.
	// YAML `tags:` with no value produces a nil *TaxonomyConfig pointer;
	// downstream code (GenerateTaxonomyPages, ResolveTaxonomyLayout)
	// dereferences the pointer without nil checks, causing a panic.
	// Render defaults to true via ShouldRender() (nil *bool = true).
	for name, tc := range cfg.Taxonomies {
		if tc == nil {
			cfg.Taxonomies[name] = &TaxonomyConfig{}
		}
	}

	// "posts:" with nothing after it is the same as "posts: {}" (issue #1670).
	for name, src := range cfg.Sources {
		if src == nil {
			cfg.Sources[name] = &SourceConfig{}
		}
	}
}

// DetectConfigFile finds the config file in the given directory.
func DetectConfigFile(dir string) (string, error) {
	candidates := []string{
		"alloy.config.yaml",
		"alloy.config.yml",
		"alloy.config.toml",
		"alloy.config.json",
	}
	for _, name := range candidates {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("no config file found in %s (expected alloy.config.yaml, .yml, .toml, or .json)", dir)
}

// MergeFlags merges CLI flag values into a loaded config.
// Flag values override config file values. Flags not present in the
// map leave config values unchanged.
func MergeFlags(cfg *Config, flags map[string]interface{}) {
	if v, ok := flags["output"]; ok {
		if s, ok := v.(string); ok {
			cfg.Build.Output = s
		}
	}
	if v, ok := flags["verbose"]; ok {
		if b, ok := v.(bool); ok {
			cfg.Verbose = b
		}
	}
	if v, ok := flags["quiet"]; ok {
		if b, ok := v.(bool); ok {
			cfg.Quiet = b
		}
	}
	if v, ok := flags["refetch"]; ok {
		if b, ok := v.(bool); ok {
			cfg.Refetch = b
		}
	}
	if v, ok := flags["fail-on-broken-links"]; ok {
		if b, ok := v.(bool); ok {
			cfg.Links.FailOnBroken = b
		}
	}
	if v, ok := flags["root"]; ok {
		if s, ok := v.(string); ok && s != "" {
			abs, err := filepath.Abs(s)
			if err == nil {
				cfg.ProjectRoot = abs
			}
		}
	}
}

// Validate checks a loaded config for semantic errors: missing required
// fields, invalid values (e.g., negative timeout), and constraint
// violations. Returns nil if the config is valid.
func Validate(cfg *Config) error {
	if cfg.Title == "" {
		return fmt.Errorf("validation error: title must not be empty")
	}
	if cfg.BaseURL == "" {
		return fmt.Errorf("validation error: baseURL must not be empty")
	}
	if !strings.HasPrefix(cfg.BaseURL, "http://") && !strings.HasPrefix(cfg.BaseURL, "https://") {
		return fmt.Errorf("validation error: baseURL must be a valid URL (starts with http:// or https://)")
	}
	if cfg.Plugins.Timeout < 0 {
		return fmt.Errorf("validation error: plugins timeout must not be negative (got %d)", cfg.Plugins.Timeout)
	}
	if _, err := cfg.TimezoneLocation(); err != nil {
		return fmt.Errorf("validation error: %w", err)
	}
	for i, prefix := range cfg.Links.Ignore {
		if !strings.HasPrefix(prefix, "/") {
			return fmt.Errorf("validation error: links.ignore[%d] must be a path that starts with / (got %q)", i, prefix)
		}
	}
	// A collection's order is "asc" or "desc"; empty means "desc"
	// (issue #1418). Names in order, so the same config fails the same way.
	collNames := make([]string, 0, len(cfg.Collections))
	for name := range cfg.Collections {
		collNames = append(collNames, name)
	}
	sort.Strings(collNames)
	for _, name := range collNames {
		c := cfg.Collections[name]
		if c == nil || c.Order == "" || c.Order == "asc" || c.Order == "desc" {
			continue
		}
		return fmt.Errorf("validation error: collections.%s.order must be \"asc\" or \"desc\" (got %q)", name, c.Order)
	}

	structDir := func(configured, fallback string) string {
		if configured != "" {
			return strings.TrimRight(configured, "/\\")
		}
		return fallback
	}
	baseDirs := map[string]bool{
		structDir(cfg.Structure.Content, "content"):       true,
		structDir(cfg.Structure.Layouts, "layouts"):       true,
		structDir(cfg.Structure.Data, "data"):             true,
		structDir(cfg.Structure.Assets, "assets"):         true,
		structDir(cfg.Structure.Static, "static"):         true,
		structDir(cfg.Structure.Plugins, "plugins"):       true,
		structDir(cfg.Structure.Components, "components"): true,
	}
	seen := make(map[string]bool)
	for i := range cfg.Watch {
		from := strings.TrimRight(cfg.Watch[i].From, "/\\")
		if from == "" {
			return fmt.Errorf("validation error: watch[%d].from must not be empty", i)
		}

		switch cfg.Watch[i].Type {
		case "content", "layout", "data":
		default:
			return fmt.Errorf("validation error: watch[%d].type must be content, layout, or data", i)
		}

		if seen[from] {
			return fmt.Errorf("validation error: duplicate watch from: %q", from)
		}
		seen[from] = true

		for baseDir := range baseDirs {
			if from == baseDir || strings.HasPrefix(from, baseDir+"/") || strings.HasPrefix(from, baseDir+"\\") {
				return fmt.Errorf("validation error: watch from: %q overlaps base structure directory %q", from, baseDir)
			}
		}

		isGlob := strings.ContainsAny(from, "*?[{")
		statTarget := from
		if isGlob {
			if idx := strings.IndexAny(from, "*?[{"); idx > 0 {
				statTarget = filepath.Dir(from[:idx])
			} else {
				return fmt.Errorf("validation error: watch[%d].from %q has no directory prefix before glob — would watch the entire project root", i, from)
			}
		}
		if statTarget != "" && statTarget != "." {
			statPath := statTarget
			if cfg.ProjectRoot != "" {
				statPath = filepath.Join(cfg.ProjectRoot, statTarget)
			}
			info, err := os.Stat(statPath)
			if err != nil {
				if os.IsNotExist(err) {
					if isGlob {
						return fmt.Errorf("validation error: watch from: %q glob root %q does not exist", from, statTarget)
					}
					return fmt.Errorf("validation error: watch from: %q directory does not exist", from)
				}
				return fmt.Errorf("validation error: watch from: %q: %w", from, err)
			}
			if !info.IsDir() {
				if isGlob {
					return fmt.Errorf("validation error: watch from: %q glob root %q is not a directory", from, statTarget)
				}
				return fmt.Errorf("validation error: watch from: %q is not a directory", from)
			}
		}
	}

	if err := validateWriteContainment(cfg); err != nil {
		return err
	}

	return nil
}

// validateWriteContainment enforces the write containment rule (issue #1254):
// a path Alloy reads from may leave the project, a path Alloy writes to may
// not. `build.output` must resolve inside the project root and
// `passthrough[N].to` inside the output directory, while `passthrough[N].from`
// is deliberately left alone — it reads, and PLAN.md §1h supports absolute and
// `../relative` values there for cross-project asset sharing.
//
// The plugin path enforces the same bounds on writes via validateOnConfigPath;
// its messages are prefixed `onConfig:` so a reader can tell which source
// failed, which is why the two are kept separate rather than shared verbatim.
//
// It leaves an absolute `build.output` as the path from the project root.
func validateWriteContainment(cfg *Config) error {
	// build.output must land inside the project root, and must not be the root
	// itself: with build.clean defaulting to true, an output directory equal to
	// the project root deletes the source project.
	if cfg.Build.Output != "" {
		outAbs, rootAbs, ok := resolveUnder(cfg.ProjectRoot, cfg.Build.Output)
		switch {
		case !ok:
			return fmt.Errorf("validation error: build.output: path %q writes outside the project root", cfg.Build.Output)
		case outAbs == rootAbs:
			return fmt.Errorf("validation error: build.output: path %q resolves to the project root, which the output clean would delete", cfg.Build.Output)
		case filepath.IsAbs(cfg.Build.Output) && rootAbs != "":
			// The same folder from the project root, as everything that reads
			// it expects: the servers join it to the root, and the build
			// compares it with the folders it must not empty (issue #1784).
			if rel, err := filepath.Rel(rootAbs, outAbs); err == nil {
				cfg.Build.Output = rel
			}
		}
	}

	// passthrough[N].to must land inside the resolved output directory. The
	// output directory itself is a legal destination — `to: "."` means "copy
	// into _site".
	outputDir := resolvePath(cfg.ProjectRoot, cfg.Build.Output)
	for i, m := range cfg.Passthrough {
		if m.From == "" {
			return fmt.Errorf("validation error: passthrough[%d].from: missing", i)
		}
		if _, _, ok := resolveUnder(outputDir, m.To); m.To != "" && !ok {
			return fmt.Errorf("validation error: passthrough[%d].to: path %q writes outside the output directory", i, m.To)
		}
		if copiesItself(resolvePath(cfg.ProjectRoot, m.From), outputDir, m) {
			return fmt.Errorf("validation error: passthrough[%d].from: %q contains the output directory", i, m.From)
		}
	}

	return nil
}

// copiesItself reports whether copying the folder from, as m says, would go on
// copying its own copy, since from contains the output directory (issue
// #1690). It wouldn't when m.Exclude leaves out the output directory, the copy
// in it, or a folder on the way there.
func copiesItself(from, outputDir string, m PassthroughMapping) bool {
	if strings.ContainsAny(m.From, "*?[{") {
		return false // a glob copies only files that are there when it starts
	}
	output, _, ok := resolveUnder(from, outputDir)
	if !ok {
		return false
	}
	toOutput, err := filepath.Rel(from, output)
	if err != nil {
		return false
	}
	// The output directory again, in the copy.
	again := filepath.Join(toOutput, m.To, toOutput)
	if again == "." {
		return false // the output directory onto itself
	}
	folder := ""
	for _, name := range strings.Split(again, string(filepath.Separator)) {
		folder = filepath.Join(folder, name)
		// The copy reports a pattern that isn't valid.
		if excluded, err := fileutil.MatchExclude(m.Exclude, folder); excluded || err != nil {
			return false
		}
	}
	return true
}

// resolvePath joins a relative value onto base and returns absolute values
// unchanged, mirroring the pipeline's resolveDir so validation and the build
// agree on where a path lands.
func resolvePath(base, dir string) string {
	if base == "" || filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return filepath.Clean(filepath.Join(base, dir))
}

// resolveUnder resolves dir against base and reports whether the result is
// still inside base. Containment is checked on the resolved path, not the raw
// string: `css/../../..` only escapes once Join and Clean collapse it, and
// `subdir/../dist` only proves legal after the same collapse. An absolute dir
// is reported as outside unless it genuinely lies under base — it is never
// silently reinterpreted as a path within it.
func resolveUnder(base, dir string) (resolved, baseAbs string, ok bool) {
	if base == "" {
		return "", "", true
	}
	baseAbs = filepath.Clean(base)
	resolved = resolvePath(base, dir)
	if resolved == baseAbs {
		return resolved, baseAbs, true
	}
	rel, err := filepath.Rel(baseAbs, resolved)
	if err != nil {
		return resolved, baseAbs, false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return resolved, baseAbs, false
	}
	return resolved, baseAbs, true
}
