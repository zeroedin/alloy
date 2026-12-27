package pipeline

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/cascade"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/data"
	"github.com/zeroedin/alloy/internal/ordered"
	"github.com/zeroedin/alloy/internal/plugin"
	tmpl "github.com/zeroedin/alloy/internal/template"
)

// This file works out where the values on a failing template line came from,
// for the build error (issue #1543). It runs only after a failure. It reads
// the files the page's data comes from again. When none of them has the
// value the page used, a hook set it, and it runs the hooks again to see
// which one. A source is named only when it gives the very value the page
// used: no source is better than a wrong one.

// valueTracer finds where the values page rendered with came from.
type valueTracer struct {
	rc   *RenderContext
	page *content.Page
	// hooksRan says that the content hooks, which can change a page's data,
	// had run when the page rendered.
	hooksRan bool

	own *content.Page // page as its file has it, once read
	raw []byte        // that file
}

// withValues adds to err, a failure to render the template src for page,
// where the values on the failing line came from.
func (rc *RenderContext) withValues(page *content.Page, src string, hooksRan bool, err error) error {
	var be *builderr.Error
	var te *tmpl.Error
	if rc.State == nil || !errors.As(err, &be) || !errors.As(err, &te) || be.Line == 0 && be.Markup == "" {
		return err
	}
	ctx := rc.templateContext(page).ToMap()
	vars := map[string]interface{}{
		"page": ctx["page"],
		"site": siteVar{"data": rc.SiteData},
	}
	as, _ := page.FrontMatter["_paginationAs"].(string)
	if as != "" {
		vars[as] = ctx[as]
	}
	t := &valueTracer{rc: rc, page: page, hooksRan: hooksRan}
	layoutsDir := resolveDir(rc.Cfg.ProjectRoot, rc.Cfg.Structure.Layouts)
	seen := map[string]bool{}
	for _, path := range tmpl.FailingPaths(src, layoutsDir, te, vars) {
		if len(path.Keys) == 0 && path.Root != as {
			continue // page or site itself, given to a partial
		}
		v, ok := readPath(path, vars)
		if !ok {
			be.Untraced = true
			continue
		}
		if seen[v.name] {
			continue
		}
		seen[v.name] = true
		if !v.set {
			be.Values = append(be.Values, builderr.Value{Name: v.name, Unset: true})
			continue
		}
		var sources []builderr.Value
		switch {
		case v.root == as:
			sources = t.paginated(v.keys, v.value)
		case v.root == "page":
			sources = t.pageValue(v.keys, v.value)
		case len(v.keys) > 1: // site.data and a key
			sources = t.data(v.keys[1:], v.value, false)
		}
		be.Untraced = be.Untraced || len(sources) == 0
		for _, source := range sources {
			source.Name = v.name
			be.Values = append(be.Values, source)
		}
	}
	return err
}

// siteVar is site in a template, with only what can be traced.
type siteVar map[string]interface{}

// readValue is a value a template reads by a path.
type readValue struct {
	name  string        // the path, with the keys it has in brackets worked out
	root  string        // the variable it starts with
	keys  []interface{} // where the value is: page.tags.first is at tags, 0
	value interface{}
	set   bool // false when there's no such value
	// workedOut is true for something a template works out from value, such as
	// its size.
	workedOut bool
}

// readPath reads path among vars as a template does. When a key in brackets
// has no value, that key is what it returns: page.n for site.data.team[page.n].
// ok is false when it can't tell what the template read.
func readPath(path tmpl.ValuePath, vars map[string]interface{}) (v readValue, ok bool) {
	if !path.Known {
		return v, false
	}
	v = readValue{name: path.Root, root: path.Root, value: vars[path.Root], set: true}
	inside := true // the keys so far lead to a value, not to its size
	for _, key := range path.Keys {
		if nested, isPath := key.(tmpl.ValuePath); isPath {
			index, ok := readPath(nested, vars)
			if !ok || index.workedOut {
				return v, false
			}
			if index.value == nil {
				return index, true
			}
			key = index.value
			if n, ok := wholeNumber(key); ok {
				key = n
			}
		}
		if _, isSite := v.value.(siteVar); isSite && key != "data" {
			return v, false // such as site.title
		}
		v.name += keyName(key)
		if !inside {
			continue
		}
		child, childKey, found := templateChild(v.value, key)
		if !found && key == "to_liquid" {
			continue // Liquid's name for the value itself
		}
		if !found {
			v.value, v.set = nil, false
			return v, true
		}
		if childKey == nil {
			inside, v.workedOut = false, true
			continue
		}
		v.keys, v.value = append(v.keys, childKey), child
	}
	return v, true
}

var plainKey = regexp.MustCompile(`^[\w-]+$`)

// keyName returns key as a path shows it: .count, [1] or ["two words"].
func keyName(key interface{}) string {
	if s, ok := key.(string); ok {
		if plainKey.MatchString(s) {
			return "." + s
		}
		return fmt.Sprintf("[%q]", s)
	}
	return fmt.Sprintf("[%v]", key)
}

// wholeNumber returns v, a number from a data file or a plugin, as an int.
func wholeNumber(v interface{}) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), n == float64(int(n))
	}
	return 0, false
}

// templateChild returns what a template reads for key in v, and the key it
// has there: 0 for a list's first. The key is nil for something worked out
// from v itself, such as its size.
func templateChild(v, key interface{}) (child, childKey interface{}, found bool) {
	if m, ok := v.(*ordered.Map); ok {
		// Unlike a map from front matter, a data file's map reads its key
		// 2024 for [2024] too.
		name := fmt.Sprint(key)
		key = name
		if name == "size" || name == "first" {
			// It reads its own size and first before its keys.
			if read, _, _ := m.LiquidGet(nil, name); !m.Has(name) || !sameValue(read, m.Get(name)) {
				return nil, nil, true
			}
		}
	}
	if child, ok := childOf(v, key); ok {
		return child, key, true
	}
	kind := reflect.ValueOf(v).Kind()
	list := kind == reflect.Slice || kind == reflect.Array
	switch key := key.(type) {
	case int:
		if n := reflect.ValueOf(v); list && key < 0 && n.Len()+key >= 0 {
			return n.Index(n.Len() + key).Interface(), n.Len() + key, true
		}
	case string:
		switch n := reflect.ValueOf(v); {
		case key == "size" && (list || kind == reflect.Map || kind == reflect.String),
			key == "empty" && (list || kind == reflect.String),
			(key == "first" || key == "last") && kind == reflect.String:
			return nil, nil, true
		case key == "first" && list && n.Len() > 0:
			return n.Index(0).Interface(), 0, true
		case key == "last" && list && n.Len() > 0:
			return n.Index(n.Len() - 1).Interface(), n.Len() - 1, true
		}
	}
	return nil, nil, false
}

// childOf returns the value key has in v, a map or a list.
func childOf(v, key interface{}) (interface{}, bool) {
	switch key := key.(type) {
	case string:
		if m, ok := v.(*ordered.Map); ok {
			return m.GetValue(key)
		}
		if m := reflect.ValueOf(v); m.Kind() == reflect.Map && m.Type().Key().Kind() == reflect.String {
			if child := m.MapIndex(reflect.ValueOf(key).Convert(m.Type().Key())); child.IsValid() {
				return child.Interface(), true
			}
		}
	case int:
		if l := reflect.ValueOf(v); l.Kind() == reflect.Slice && key >= 0 && key < l.Len() {
			return l.Index(key).Interface(), true
		}
	}
	return nil, false
}

// valueAt returns the value keys lead to in v.
func valueAt(v interface{}, keys []interface{}) (interface{}, bool) {
	for _, key := range keys {
		var ok bool
		if v, ok = childOf(v, key); !ok {
			return nil, false
		}
	}
	return v, true
}

// sameValue reports whether a and b are the same data. A plugin gets and
// returns JSON, so a number it leaves alone comes back as another type.
func sameValue(a, b interface{}) bool {
	x, errX := json.Marshal(convertOrderedValue(a))
	y, errY := json.Marshal(convertOrderedValue(b))
	if errX != nil || errY != nil {
		return reflect.DeepEqual(a, b)
	}
	return bytes.Equal(x, y)
}

// ── site.data ─────────────────────────────────────────────────────────

// data returns where value, at keys in site.data, came from. inPage says that
// it's in a page's own data, which a build merges before onAfterValidation
// runs.
func (t *valueTracer) data(keys []interface{}, value interface{}, inPage bool) []builderr.Value {
	key, ok := keys[0].(string)
	if !ok {
		return nil
	}
	ps, cfg := t.rc.State, t.rc.Cfg
	if _, isSource := ps.SourceData[key]; !isSource {
		file, rest := data.FindFile(resolveDir(cfg.ProjectRoot, cfg.Structure.Data), keys)
		if path, ok := cfg.Data.Files[key]; ok {
			file, rest = filepath.Join(cfg.ProjectRoot, path), keys[1:]
		}
		if file != "" {
			if loaded, err := data.Load(file); err == nil {
				if v, ok := valueAt(loaded, rest); ok && sameValue(v, value) {
					return []builderr.Value{{File: file, Line: yamlFileLine(file, rest)}}
				}
			}
		}
	}

	if ps.Hooks == nil || !ps.Hooks.HasHooks(plugin.OnDataFetched) && !ps.Hooks.HasHooks(plugin.OnAfterValidation) {
		return nil
	}
	siteData, err := loadSiteData(cfg)
	if err != nil {
		return nil
	}
	if siteData == nil {
		siteData = make(map[string]interface{})
	}
	for k, v := range ps.SourceData {
		siteData[k] = v
	}
	var by *builderr.Value // the last hook that changed the value
	found := func() []builderr.Value {
		if v, ok := valueAt(siteData, keys); by != nil && ok && sameValue(v, value) {
			return []builderr.Value{*by}
		}
		return nil
	}
	var fetched []builderr.Value // found after onDataFetched
	if ps.Hooks.HasHooks(plugin.OnDataFetched) {
		before, _ := valueAt(siteData, keys)
		result, file, ok := t.replay(plugin.OnDataFetched, siteData, before, func(result interface{}) (interface{}, bool) {
			return valueIn(result, keys)
		})
		if !ok {
			return nil
		}
		applyDataFetched(siteData, result)
		if file != "" {
			by = &builderr.Value{Plugin: file, Hook: string(plugin.OnDataFetched)}
		}
		fetched = found()
	}
	// The pages get their data before onAfterValidation.
	if !inPage && ps.Hooks.HasHooks(plugin.OnAfterValidation) {
		files, ran := ps.Hooks.FilesFor(plugin.OnAfterValidation), 0
		err := ps.Hooks.RunEachWithTimeout(plugin.OnAfterValidation,
			func(int, *plugin.HookScope) interface{} { return afterValidationPayload(ps.OutputClaims, siteData) },
			func(i int, _ *plugin.HookScope, result interface{}) error {
				ran++
				before, _ := valueAt(siteData, keys)
				if err := applyAfterValidation(siteData, result); err != nil {
					return err
				}
				if after, _ := valueAt(siteData, keys); !sameValue(before, after) {
					by = &builderr.Value{Plugin: files[i], Hook: string(plugin.OnAfterValidation)}
				}
				return nil
			})
		if sources := found(); err == nil && ran == len(files) && sources != nil {
			return sources
		}
	}
	return fetched
}

// yamlFileLine returns the line of keys' value in the YAML file at path, or
// 0: other formats don't say where a value is.
func yamlFileLine(path string, keys []interface{}) int {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml":
		if src, err := os.ReadFile(path); err == nil {
			return data.YAMLLine(src, keys)
		}
	}
	return 0
}

// replay runs the hooks on event again with payload, as the build did, and
// returns their result and the file of the plugin that set a value: the last
// one whose hook changed it from before, or "" when none did. read returns
// the value in what a hook returned, or false when it leaves it as before.
//
// ok is false when a hook failed or timed out.
func (t *valueTracer) replay(event plugin.HookName, payload, before interface{}, read func(result interface{}) (interface{}, bool)) (result interface{}, by string, ok bool) {
	hooks := t.rc.State.Hooks
	files, ran, last := hooks.FilesFor(event), 0, before
	result, err := hooks.RunWithTimeoutValidated(event, payload, func(_ string, _ int, result interface{}) error {
		if v, set := read(result); !set {
			last, by = before, ""
		} else if !sameValue(v, last) {
			last, by = v, files[ran]
		}
		ran++
		return nil
	})
	return result, by, err == nil && ran == len(files)
}

// valueIn returns the value at keys in m, an object a hook returned, and
// whether m has the first of them. The build writes back only the top-level
// keys a hook returned.
func valueIn(m interface{}, keys []interface{}) (interface{}, bool) {
	top, ok := childOf(m, keys[0])
	if !ok {
		return nil, false
	}
	v, _ := valueAt(top, keys[1:])
	return v, true
}

// ── page ──────────────────────────────────────────────────────────────

// pageValue returns where value, at keys in the page's data, came from.
func (t *valueTracer) pageValue(keys []interface{}, value interface{}) []builderr.Value {
	if len(keys) == 0 {
		return nil
	}
	page := t.page
	fromFile := page.Origin == "" && t.readFile()
	if keys[0] == "date" && !page.Date.IsZero() {
		// A template gets the page's own date, as the file or the plugin
		// that added the page set it, whatever a later hook did.
		switch {
		case page.Origin != "":
			return []builderr.Value{{Plugin: page.Origin, Hook: string(plugin.OnPagesReady)}}
		case fromFile && t.own.Date.Equal(page.Date):
			return []builderr.Value{{File: pageFile(page), Line: t.frontMatterLine(keys)}}
		}
		return nil
	}
	if set, ok := pageDataAt(page, keys); !ok || !sameValue(set, value) {
		return nil // Alloy worked it out, such as page.url
	}
	if fromFile {
		v, files := t.cascaded(keys)
		if len(files) == 1 && files[0] == "" {
			// onAfterValidation can change site.data after the page got it.
			if sources := t.data(keys, value, true); sources != nil {
				return sources
			}
		} else if len(files) > 0 && sameValue(v, value) {
			var sources []builderr.Value
			for _, file := range files {
				switch file {
				case "":
					siteValue, _ := valueAt(t.rc.State.SiteData, keys)
					sources = append(sources, t.data(keys, siteValue, true)...)
				case pageFile(page):
					sources = append(sources, builderr.Value{File: file, Line: t.frontMatterLine(keys)})
				default:
					sources = append(sources, builderr.Value{File: file, Line: yamlFileLine(file, keys)})
				}
			}
			return sources
		}
	}
	if fromFile || page.Origin != "" {
		return t.contentHook(keys, value)
	}
	return nil
}

// pageDataAt returns the value keys lead to in page's data, as a template gets
// it: a slug that is a number is text there (issue #1736).
func pageDataAt(page *content.Page, keys []interface{}) (interface{}, bool) {
	v, ok := valueAt(page.FrontMatter, keys)
	if len(keys) == 1 && keys[0] == "slug" {
		v = content.SlugText(v)
	}
	return v, ok
}

// readFile reads the page's file again into own and raw. It reports whether
// there is one.
func (t *valueTracer) readFile() bool {
	if t.own != nil {
		return true
	}
	file := pageFile(t.page)
	if file == "" {
		return false
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	own, err := content.BuildPage(t.page.RelPath, raw)
	if err != nil {
		own = &content.Page{FrontMatter: map[string]interface{}{}} // it has no front matter
	}
	t.own, t.raw = own, raw
	return true
}

// frontMatterLine returns the line of keys' value in the page's file, or 0.
func (t *valueTracer) frontMatterLine(keys []interface{}) int {
	fm, before, ok := content.YAMLFrontMatter(t.raw)
	if !ok {
		return 0
	}
	line := data.YAMLLine(fm, keys)
	if line > 0 {
		line += before
	}
	return line
}

// layerValue is a value with the file that sets it, or "" for site.data.
type layerValue struct {
	file  string
	value interface{}
}

// emptyIn is the key that inLayer adds to an object with nothing in it, for
// the layerValue with its file (issue #1770). Merging then keeps the keys that
// another layer gives the object. No file has a key like it.
const emptyIn = "\x00empty in"

// inLayer returns v with a layerValue for each value in it that merging
// replaces whole: everything but an object.
func inLayer(file string, v interface{}) interface{} {
	out := map[string]interface{}{}
	switch v := v.(type) {
	case map[string]interface{}:
		for k, item := range v {
			out[k] = inLayer(file, item)
		}
	case *ordered.Map:
		for _, e := range v.Entries() {
			out[e.Key] = inLayer(file, e.Value)
		}
	default:
		return layerValue{file, v}
	}
	if len(out) == 0 {
		out[emptyIn] = layerValue{file, nil}
	}
	return out
}

// cascaded merges the layers of the page's data again, as applyBatchContext
// does, and returns the value at keys and the files it's from. That's one
// file, unless the value is a map that several files add to.
func (t *valueTracer) cascaded(keys []interface{}) (interface{}, []string) {
	key, ok := keys[0].(string)
	if !ok {
		return nil, nil
	}
	ps := t.rc.State
	layer := func(file string, values map[string]interface{}) map[string]interface{} {
		if v, ok := values[key]; ok {
			return map[string]interface{}{key: inLayer(file, v)}
		}
		return nil
	}
	var folder map[string]interface{}
	if len(ps.CascadeData) > 0 {
		files, err := cascade.FolderFiles(ps.ContentDir, t.page.RelPath)
		if err != nil {
			return nil, nil
		}
		for _, f := range files {
			folder = cascade.DeepMerge(folder, layer(f.Path, f.Data))
		}
	}
	merged := cascade.BuildContext(layer("", ps.SiteData), folder, layer(pageFile(t.page), t.own.FrontMatter)).Get(key)

	for i, key := range keys[1:] {
		if set, ok := merged.(layerValue); ok {
			v, ok := valueAt(set.value, keys[i+1:])
			if !ok {
				return nil, nil
			}
			return v, []string{set.file}
		}
		if merged, ok = childOf(merged, key); !ok {
			return nil, nil
		}
	}
	var files []string
	v := t.withoutLayers(merged, &files)
	if s, ok := v.(string); ok && len(keys) == 1 {
		v = t.interpolated(map[string]interface{}{key: s})[key]
	}
	return v, files
}

// withoutLayers returns v without its layerValues, and adds their files to
// files.
func (t *valueTracer) withoutLayers(v interface{}, files *[]string) interface{} {
	switch v := v.(type) {
	case layerValue:
		if !slices.Contains(*files, v.file) {
			*files = append(*files, v.file)
			slices.Sort(*files)
		}
		return v.value
	case map[string]interface{}:
		out := make(map[string]interface{}, len(v))
		for k, item := range v {
			if k != emptyIn {
				out[k] = t.withoutLayers(item, files)
			}
		}
		if len(out) == 0 {
			// Its keys would say which files it's from.
			t.withoutLayers(v[emptyIn], files)
		}
		return out
	}
	return v
}

// interpolated returns fm, front matter of the page's file, with the
// templates in it rendered for the page's item, when pagination does that.
func (t *valueTracer) interpolated(fm map[string]interface{}) map[string]interface{} {
	as, _ := t.page.FrontMatter["_paginationAs"].(string)
	if as != "" && paginationPerPage(t.page.FrontMatter["pagination"]) == 1 {
		// It rendered them in this build, so an error is one more reason
		// that the value isn't the page's.
		_ = interpolateFrontMatter(&content.Page{FrontMatter: fm}, as, t.page.FrontMatter["_paginationData"], t.rc.Engine)
	}
	return fm
}

// contentHook returns the content hook that set value at keys in the page's
// data, or the hook that added the page. It runs the hooks again on the page
// as it was before them, among the other pages as they are now.
func (t *valueTracer) contentHook(keys []interface{}, value interface{}) []builderr.Value {
	ps := t.rc.State
	var added []builderr.Value // where the value is from when no hook sets it
	if t.page.Origin != "" {
		added = []builderr.Value{{Plugin: t.page.Origin, Hook: string(plugin.OnPagesReady)}}
	}
	if !t.hooksRan || ps.Hooks == nil || !hasContentHooks(ps.Hooks) {
		return added
	}
	at := slices.Index(t.rc.Pages, t.page)
	if at < 0 {
		return nil
	}
	page := *t.page
	page.FrontMatter = t.beforeHooks(keys[0])
	pages := slices.Clone(t.rc.Pages)
	pages[at] = &page

	loaded := computeUnionScope(ps.Hooks.ScopeFor(plugin.OnContentLoaded))
	if ps.Hooks.HasHooks(plugin.OnContentLoaded) && (loaded == nil || loaded.WantsField("html")) {
		rc := *t.rc
		rc.State, rc.Pages, rc.SitePages = nil, pages, tmpl.NewSitePages()
		if _, err := renderPages([]*content.Page{&page}, &rc, nil); err != nil {
			return nil
		}
	}

	var by *builderr.Value
	run := func(event plugin.HookName, payload interface{}, field string, apply func(*content.Page, interface{})) bool {
		if !ps.Hooks.HasHooks(event) {
			return true
		}
		before, _ := valueAt(page.FrontMatter, keys)
		result, file, ok := t.replay(event, payload, before, func(result interface{}) (interface{}, bool) {
			return valueIn(fieldOf(entryFor(&page, result), field), keys)
		})
		if ok && file != "" {
			by = &builderr.Value{Plugin: file, Hook: string(event)}
		}
		apply(&page, entryFor(&page, result))
		return ok
	}
	if !run(plugin.OnContentLoaded, serializePagesForHook(pages, loaded), "frontMatter", applyContentLoadedEntry) {
		return nil
	}
	ready := computeUnionScope(ps.Hooks.ScopeFor(plugin.OnDataCascadeReady))
	if !run(plugin.OnDataCascadeReady, serializePagesForCascadeHook(pages, ready), "data", applyCascadeEntry) {
		return nil
	}
	if by == nil {
		return added
	}
	if v, ok := pageDataAt(&page, keys); !ok || !sameValue(v, value) {
		return nil
	}
	return []builderr.Value{*by}
}

// beforeHooks returns the page's data as it was before the content hooks.
// What a plugin gave a page it added isn't known any more: that's the data
// as it is now, without key.
func (t *valueTracer) beforeHooks(key interface{}) map[string]interface{} {
	if t.page.Origin != "" {
		fm := copyFrontMatter(t.page.FrontMatter)
		delete(fm, key.(string))
		return fm
	}
	ps := t.rc.State
	folder := cascade.FindCascadeData(ps.CascadeData, ps.ContentBase, t.page.RelPath)
	fm := cascade.BuildContext(ps.SiteData, folder, t.own.FrontMatter).ToMap()
	for k, v := range t.page.FrontMatter {
		if k == "lang" || strings.HasPrefix(k, "_pagination") {
			fm[k] = v
		}
	}
	return t.interpolated(fm)
}

// entryFor returns the entry for page in the list of pages a hook returned,
// or nil.
func entryFor(page *content.Page, result interface{}) interface{} {
	entries, _ := result.([]interface{})
	for _, entry := range entries {
		if path := fieldOf(entry, "path"); path != page.RelPath {
			continue
		}
		if url, ok := fieldOf(entry, "url").(string); !ok || url == "" || url == page.URL {
			return entry
		}
	}
	return nil
}

// ── pagination ────────────────────────────────────────────────────────

// paginated returns where value came from, at keys in the variable that
// pagination's as names.
func (t *valueTracer) paginated(keys []interface{}, value interface{}) []builderr.Value {
	pagination := t.page.FrontMatter["pagination"]
	item, wholeList := (t.page.PageNumber-1)*paginationPerPage(pagination), false
	if paginationPerPage(pagination) > 1 { // the variable is a list of items
		if len(keys) == 0 {
			first, ok := childOf(value, 0)
			if !ok {
				return nil
			}
			value, wholeList = first, true
		} else {
			i, ok := keys[0].(int)
			if !ok {
				return nil
			}
			item, keys = item+i, keys[1:]
		}
	}

	ref, _ := fieldOf(pagination, "data").(string)
	parts := strings.Split(ref, ".")
	var sources []builderr.Value
	switch {
	case len(parts) > 2 && parts[0] == "site" && parts[1] == "data":
		sources = t.data(append([]interface{}{parts[2], item}, keys...), value, true)
	case len(parts) > 1 && parts[0] == "collections":
		listed, _ := valueAt(t.rc.CollectionsCtx, []interface{}{parts[1], item})
		for _, page := range t.rc.Pages {
			if url := fieldOf(listed, "url"); url != nil && url == page.URL {
				of := &valueTracer{rc: t.rc, page: page, hooksRan: t.hooksRan}
				sources = of.pageValue(keys, value)
				break
			}
		}
	}
	if wholeList {
		for i := range sources {
			sources[i].Line = 0 // it's the first item's
		}
	}
	return sources
}
