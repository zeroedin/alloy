package config

import (
	"reflect"
	"strings"

	"github.com/zeroedin/alloy/internal/schema"
)

// Schema returns the JSON Schema for the config file, for version. It's made
// from the Config struct, so it has every key the config reads, with its type
// and its default from ApplyDefaults. schemaKeys has the rest (issue #1548).
func Schema(version string) *schema.Node {
	defaults := Config{}
	ApplyDefaults(&defaults)
	root := keySchema(reflect.TypeOf(defaults), reflect.ValueOf(defaults), "")
	root.Required = []string{"title", "baseURL"}
	// A JSON config names its schema with this key.
	root.PatternProperties = map[string]*schema.Node{`^\$schema$`: {Type: "string"}}
	return root.Publish(version, "config", "config")
}

// schemaForms are the types a value can have besides that of its Go field.
// Each of these can also be written as a bare value, such as sitemap: false.
var schemaForms = map[string]string{
	"sitemap":            "boolean",
	"taxonomies.<name>":  "null",
	"collections.<name>": "null",
	"languages.<name>":   "null",
}

// schemaKeys describes each key of the config, and has what its Go field
// doesn't say. <name> is a key the site names itself, and [] is an item of a
// list. A new key needs an entry here. Descriptions are plain text on one
// line, since editors show them as they are.
var schemaKeys = map[string]schema.Node{
	"title":       {Description: "Site title. Templates have it as site.title.", Pattern: `[\s\S]`}, // any character, a line break too
	"baseURL":     {Description: "The site's full URL, with http:// or https://. Used for absolute URLs and the sitemap.", Pattern: "^https?://"},
	"language":    {Description: "The site's language code. Templates have it as site.language."},
	"timezone":    {Description: "The time zone dates are read and shown in, as an IANA name such as America/Los_Angeles."},
	"updateCheck": {Description: "Check for a newer Alloy version when alloy dev or alloy serve starts.", Default: new(Config).UpdateCheckValue()},

	"build":        {Description: "The output directory, and whether a build cleans it."},
	"build.output": {Description: "Directory for the built site. It must be inside the project root, and not the root itself."},
	"build.clean":  {Description: "Delete the output directory before each build.", Default: new(BuildConfig).CleanValue()},

	"content":                   {Description: "Which files are pages, and how Markdown is rendered."},
	"content.formats":           {Description: "File extensions of the files in the content directory that are pages. Other files are copied as they are."},
	"content.markdown":          {Description: "How Markdown is rendered."},
	"content.markdown.toc":      {Description: "Give Markdown pages their headings as page.toc.", Default: new(MarkdownConfig).TOCValue()},
	"content.markdown.goldmark": {Description: "Options for goldmark, the Markdown renderer."},
	"content.markdown.goldmark.unsafe": {Description: "Allow raw HTML in Markdown. When false, it's left out of the page.",
		Default: new(GoldmarkConfig).UnsafeValue()},
	"content.markdown.goldmark.typographer": {Description: "Turn straight quotes into curly ones, -- into an en dash and --- into an em dash."},
	"content.markdown.goldmark.templateTags": {Description: "Treat {{ }} and {% %} in Markdown as template syntax. When false, they're shown as text.",
		Default: new(GoldmarkConfig).TemplateTagsValue()},
	"content.markdown.goldmark.autoHeadingID": {Description: "Give headings an id, and read attributes such as {.class #id key=value} on blocks.",
		Default: new(GoldmarkConfig).AutoHeadingIDValue()},
	"content.markdown.goldmark.customElements": {Description: "Treat custom elements that span several lines as block-level HTML.",
		Default: new(GoldmarkConfig).CustomElementsValue()},

	"structure":            {Description: "The project's directories, relative to the project root."},
	"structure.content":    {Description: "Directory of the content files."},
	"structure.layouts":    {Description: "Directory of the layouts and partials."},
	"structure.assets":     {Description: "Directory of the assets that are processed."},
	"structure.static":     {Description: "Directory of the static files, copied as they are to the root of the output."},
	"structure.data":       {Description: "Directory of the data files."},
	"structure.plugins":    {Description: "Directory of the plugins."},
	"structure.components": {Description: "Directory of the components for server-side rendering. alloy serve watches it.", Experimental: true},

	"plugins":         {Description: "How plugins run."},
	"plugins.node":    {Description: "Has no effect. A plugin runs in Node when it exports runtime = \"node\"."},
	"plugins.timeout": {Description: "Hook timeout in milliseconds. What a hook that times out changed is discarded.", Minimum: schema.Number(0)},
	"plugins.workers": {Description: "How many Node processes run per-page hooks. \"auto\" is half the CPU cores, from 2 to 8.",
		OneOf: []*schema.Node{{Type: "integer"}, {Const: "auto"}}},

	"taxonomies":                  {Description: "The front matter fields that group pages by term, such as tags. Each can be left empty or have options."},
	"taxonomies.<name>":           {Description: "A front matter field that lists a page's terms."},
	"taxonomies.<name>.permalink": {Description: "URL pattern of the term pages. Without it, /<name>/:slug/."},
	"taxonomies.<name>.layout":    {Description: "Layout of the index and term pages. Without it, the taxonomy's name."},
	"taxonomies.<name>.render": {Description: "Make pages for the taxonomy. When false, templates still have its terms.",
		Default: new(TaxonomyConfig).ShouldRender()},

	"collections":               {Description: "Sections of the content directory to make collections of, and how to sort them."},
	"collections.<name>":        {Description: "A section, by its directory's name."},
	"collections.<name>.sortBy": {Description: "Front matter field to sort by.", Default: "date"},
	"collections.<name>.order":  {Description: "Sort direction.", Enum: []string{"asc", "desc"}, Default: "desc"},

	"pagination":      {Description: "The URLs of paginated pages."},
	"pagination.path": {Description: "The URL segment before the page number, as in /articles/page/2/."},

	"data":              {Description: "Data files outside the data directory."},
	"data.files":        {Description: "YAML, TOML or JSON files to load into site.data, by the name they get there."},
	"data.files.<name>": {Description: "Path of the data file, relative to the project root.", Pattern: `[\s\S]`},

	"sources":        {Description: "Data to fetch from REST APIs, GraphQL endpoints and plugins for each build."},
	"sources.<name>": {Description: "A data source.", Required: []string{"type"}},
	"sources.<name>.type": {Description: "Where the data comes from: a REST API, a GraphQL endpoint or a plugin.",
		Enum: []string{"rest", "graphql", "plugin"}},
	"sources.<name>.url":            {Description: "URL to fetch. For type rest.", Pattern: `[\s\S]`},
	"sources.<name>.endpoint":       {Description: "URL of the GraphQL endpoint. For type graphql.", Pattern: `[\s\S]`},
	"sources.<name>.query":          {Description: "GraphQL query. For type graphql."},
	"sources.<name>.headers":        {Description: "Request headers. For types rest and graphql."},
	"sources.<name>.headers.<name>": {Description: "The header's value. ${NAME} in it reads an environment variable."},
	"sources.<name>.plugin":         {Description: "Name of the plugin's source handler. For type plugin.", Pattern: `[\s\S]`},
	"sources.<name>.cache":          {Description: "How many seconds to reuse the fetched data. Without it, every build fetches the data."},
	"sources.<name>.as":             {Description: "The data's name in site.data. Without it, the source's own name."},

	"passthrough":           {Description: "Files outside the static directory to copy to the output."},
	"passthrough[]":         {Required: []string{"from"}},
	"passthrough[].from":    {Description: "File, directory or glob pattern to copy, relative to the project root.", Pattern: `[\s\S]`},
	"passthrough[].to":      {Description: "Where to copy it in the output directory. \".\" is the directory itself."},
	"passthrough[].exclude": {Description: "Glob patterns of files to leave out."},

	"watch":   {Description: "Directories outside the project's own that alloy dev and alloy serve watch."},
	"watch[]": {Required: []string{"from", "type"}},
	"watch[].from": {Description: "Directory or glob pattern to watch. It can't be inside one of the project's own directories.",
		Pattern: `[^/\\]`}, // Validate counts slashes alone as empty
	"watch[].type": {Description: "What a change there counts as.", Enum: []string{"content", "layout", "data"}},

	"sitemap":            {Description: "Options for sitemap.xml, or false for no sitemap.", Default: true},
	"sitemap.changefreq": {Description: "How often pages change, for pages that don't say.", Enum: schema.ChangeFreqs},
	"sitemap.priority": {Description: "Priority of pages that don't say, from 0.0 to 1.0.",
		Minimum: schema.Number(0), Maximum: schema.Number(1)},

	// Issue #1561 adds links to Config.
	"links":              {Description: "The check for broken links within the site."},
	"links.ignore":       {Description: "Paths that aren't checked, because something other than Alloy serves them."},
	"links.ignore[]":     {Description: "The start of a path, such as /api/.", Pattern: "^/"},
	"links.failOnBroken": {Description: "Make a broken link fail alloy build and alloy serve."},

	"languages":                       {Description: "The languages of a multilingual site, by code. Each has its content in a directory with that name."},
	"languages.<name>":                {Description: "A language, by its code."},
	"languages.<name>.title":          {Description: "The site's title in this language."},
	"languages.<name>.weight":         {Description: "Sort order. The language with the lowest weight is the default one."},
	"languages.<name>.root":           {Description: "Put this language at the site's root instead of under /<code>/."},
	"languages.<name>.strings":        {Description: "Text for shared layouts. Templates have it as site.language.strings."},
	"languages.<name>.strings.<name>": {Description: "The text in this language."},

	"ssr":         {Description: "Server-side rendering of custom elements with a command.", Experimental: true, Required: []string{"command"}},
	"ssr.command": {Description: "Command that reads a page's HTML and writes it back rendered.", Pattern: `[\s\S]`},
	"ssr.mode": {Description: "exec starts the command for each page. stream starts it once and sends it one page at a time.",
		Enum: []string{"exec", "stream"}, Default: "exec"},
	"ssr.timeout": {Description: "How long a page can take, with a unit, such as 10s or 500ms.", Default: "30s"},
}

// keySchema returns the schema of the config key at path, a field of type t.
// def is its value in the default config, or invalid when it's not in there.
func keySchema(t reflect.Type, def reflect.Value, path string) *schema.Node {
	if t.Kind() == reflect.Pointer {
		if def.IsValid() {
			def = def.Elem() // invalid when it's nil
		}
		return keySchema(t.Elem(), def, path)
	}

	n := schemaKeys[path]
	switch t.Kind() {
	case reflect.Struct:
		n.Type = "object"
		n.Properties = map[string]*schema.Node{}
		n.AdditionalProperties = false
		for i := range t.NumField() {
			f := t.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if !f.IsExported() || name == "" || name == "-" {
				continue
			}
			var fieldDef reflect.Value
			if def.IsValid() {
				fieldDef = def.Field(i)
			}
			key := keySchema(f.Type, fieldDef, strings.TrimPrefix(path+"."+name, "."))
			if f.Type.Kind() == reflect.Bool { // a *bool can have another default
				key.Default = false
			}
			n.Properties[name] = key
		}
	case reflect.Map:
		n.Type = "object"
		n.AdditionalProperties = keySchema(t.Elem(), reflect.Value{}, path+".<name>")
	case reflect.Slice:
		n.Type = "array"
		n.Items = keySchema(t.Elem(), reflect.Value{}, path+"[]")
	case reflect.String:
		n.Type = "string"
	case reflect.Bool:
		n.Type = "boolean"
	case reflect.Int:
		n.Type = "integer"
	case reflect.Float64:
		n.Type = "number"
	}
	if t.Kind() != reflect.Struct && def.IsValid() && !def.IsZero() {
		n.Default = def.Interface()
	}

	form, ok := schemaForms[path]
	if !ok {
		return &n
	}
	either := &schema.Node{Description: n.Description, Default: n.Default}
	n.Description, n.Default = "", nil
	// The object comes first: for a misspelled key in it, an editor shows what
	// the first form expects.
	either.OneOf = []*schema.Node{&n, {Type: form}}
	return either
}
