package pipeline

import (
	"fmt"
	"log"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"sync"

	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/cache"
	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/ordered"
	"github.com/zeroedin/alloy/internal/plugin"
	"github.com/zeroedin/alloy/internal/validation"
)

func computeUnionScope(scopes []*plugin.HookScope) *plugin.HookScope {
	if len(scopes) == 0 {
		return nil
	}
	for _, s := range scopes {
		if s == nil {
			return nil
		}
	}

	union := &plugin.HookScope{}

	hasAll := false
	hasGlob := false
	hasTaxonomy := false
	allPagesExplicit := true
	var globs []string
	for _, s := range scopes {
		if !s.Pages.Explicit {
			allPagesExplicit = false
		}
		switch s.Pages.Mode {
		case plugin.PagesScopeNone:
			// Hook opted out of pages — does not widen the union.
		case plugin.PagesScopeAll:
			hasAll = true
		case plugin.PagesScopeGlob:
			hasGlob = true
			globs = append(globs, s.Pages.Glob)
		case plugin.PagesScopeTaxonomy:
			hasTaxonomy = true
			if union.Pages.Taxonomies == nil {
				union.Pages.Taxonomies = make(map[string][]string)
			}
			for k, v := range s.Pages.Taxonomies {
				existing := union.Pages.Taxonomies[k]
				seen := make(map[string]bool, len(existing)+len(v))
				for _, t := range existing {
					seen[t] = true
				}
				for _, t := range v {
					if !seen[t] {
						existing = append(existing, t)
						seen[t] = true
					}
				}
				union.Pages.Taxonomies[k] = existing
			}
		}
	}
	if hasAll || (hasGlob && hasTaxonomy) {
		union.Pages.Mode = plugin.PagesScopeAll
	} else if hasGlob {
		allSame := true
		for _, g := range globs {
			if g != globs[0] {
				allSame = false
				break
			}
		}
		if allSame {
			union.Pages.Mode = plugin.PagesScopeGlob
			union.Pages.Glob = globs[0]
		} else {
			union.Pages.Mode = plugin.PagesScopeAll
		}
	} else if hasTaxonomy {
		union.Pages.Mode = plugin.PagesScopeTaxonomy
	}
	union.Pages.Explicit = allPagesExplicit

	allFields := false
	fieldSet := make(map[string]bool)
	for _, s := range scopes {
		if s.PageFields == nil {
			allFields = true
			break
		}
		for _, f := range s.PageFields {
			if f == "*" {
				allFields = true
				break
			}
			fieldSet[f] = true
		}
		if allFields {
			break
		}
	}
	if allFields {
		union.PageFields = nil
	} else {
		union.PageFields = make([]string, 0, len(fieldSet))
		for f := range fieldSet {
			union.PageFields = append(union.PageFields, f)
		}
	}

	allData := false
	dataSet := make(map[string]bool)
	hasData := false
	for _, s := range scopes {
		if s.Data != nil {
			hasData = true
			for _, d := range s.Data {
				if d == "*" {
					allData = true
					break
				}
				dataSet[d] = true
			}
			if allData {
				break
			}
		}
	}
	if allData {
		union.Data = []string{"*"}
	} else if hasData {
		union.Data = make([]string, 0, len(dataSet))
		for d := range dataSet {
			union.Data = append(union.Data, d)
		}
	}

	return union
}

func matchPageGlob(pattern, pageURL string) bool {
	if strings.Contains(pattern, "**") {
		parts := strings.SplitN(pattern, "**", 2)
		prefix := parts[0]
		suffix := parts[1]
		if !strings.HasPrefix(pageURL, prefix) {
			return false
		}
		if suffix == "" || suffix == "/" {
			return true
		}
		rest := pageURL[len(prefix):]
		// Zero-segment match: ** matches nothing, check rest against suffix directly.
		trimSuffix := strings.TrimPrefix(suffix, "/")
		if matched, err := path.Match(trimSuffix, rest); err != nil {
			log.Printf("warning: invalid glob pattern %q: %v", pattern, err)
			return false
		} else if matched {
			return true
		}
		suffixSegments := strings.Count(suffix, "/")
		restParts := strings.Split(rest, "/")
		for i := 0; i <= len(restParts)-suffixSegments-1; i++ {
			candidate := strings.Join(restParts[i:], "/")
			matched, err := path.Match("*"+suffix, candidate)
			if err != nil {
				log.Printf("warning: invalid glob pattern %q: %v", pattern, err)
				return false
			}
			if matched {
				return true
			}
		}
		return false
	}
	matched, err := path.Match(pattern, pageURL)
	if err != nil {
		log.Printf("warning: invalid glob pattern %q: %v", pattern, err)
		return false
	}
	return matched
}

func serializePagesForHook(pages []*content.Page, scope *plugin.HookScope) []plugin.HookPagePayload {
	if scope != nil && scope.Pages.Mode == plugin.PagesScopeNone {
		return nil
	}
	result := make([]plugin.HookPagePayload, 0, len(pages))
	for _, page := range pages {
		if scope != nil && scope.Pages.Mode == plugin.PagesScopeGlob {
			if !matchPageGlob(scope.Pages.Glob, page.URL) {
				continue
			}
		}
		p := plugin.HookPagePayload{
			Path: page.RelPath,
			URL:  page.URL,
		}
		if scope == nil || scope.WantsField("frontMatter") {
			p.FrontMatter = convertedFrontMatter(page)
		}
		if scope == nil || scope.WantsField("content") {
			p.Content = string(page.Content)
		}
		if scope == nil || scope.WantsField("html") {
			p.HTML = page.HTML()
		}
		result = append(result, p)
	}
	return result
}

func serializePagesForCascadeHook(pages []*content.Page, scope *plugin.HookScope) []plugin.HookCascadePayload {
	if scope != nil && scope.Pages.Mode == plugin.PagesScopeNone {
		return nil
	}
	result := make([]plugin.HookCascadePayload, 0, len(pages))
	for _, page := range pages {
		if scope != nil && scope.Pages.Mode == plugin.PagesScopeGlob {
			if !matchPageGlob(scope.Pages.Glob, page.URL) {
				continue
			}
		}
		result = append(result, plugin.HookCascadePayload{
			Path: page.RelPath,
			URL:  page.URL,
			Data: convertedFrontMatter(page),
		})
	}
	return result
}

// hookPageKey is a page's path and URL, which together name one page: a
// paginated source file makes several pages with one path (issue #1391).
type hookPageKey struct {
	path string
	url  string
}

// matchHookEntries finds the page each entry a page hook returned belongs
// to, among the pages sent to it (sent). It returns one index into pages
// per entry. An entry is matched by its path and url. With no url, or a url no page sent has, it is
// matched by path alone when only one page sent has that path. An entry
// whose url is another sent page's is not: its path and url disagree. Every page
// sent gets at most one entry. An entry that can't be placed on exactly one
// page with no entry yet is an error naming its path, and an entry that
// isn't an object is an error too: nothing is guessed (issues #1391,
// #1399). Every entry is checked before any is applied, so an error
// leaves every page as it was.
func matchHookEntries(pages []*content.Page, sent []hookPageKey, returned []interface{}) ([]int, error) {
	sentKeys := make(map[hookPageKey]bool, len(sent))
	for _, k := range sent {
		sentKeys[k] = true
	}
	byKey := make(map[hookPageKey]int, len(sent))
	byPath := make(map[string][]int, len(sent))
	sentURLs := make(map[string]bool, len(sent))
	for i, page := range pages {
		k := hookPageKey{path: page.RelPath, url: page.URL}
		if !sentKeys[k] {
			continue
		}
		byKey[k] = i
		byPath[k.path] = append(byPath[k.path], i)
		sentURLs[k.url] = true
	}

	matches := make([]int, len(returned))
	taken := make(map[int]bool, len(returned))
	for n, entry := range returned {
		m, ok := toGoMap(entry)
		if !ok {
			return nil, fmt.Errorf("entry %d of %d isn't an object, so a page sent to the hook gets no entry: give each page sent one object", n+1, len(returned))
		}
		path, _ := m["path"].(string)
		candidates := byPath[path]
		if len(candidates) == 0 {
			return nil, fmt.Errorf("an entry has path %q, which no page sent to the hook has: give each entry the path and url of the page it is for", path)
		}
		url, _ := m["url"].(string)
		i, ok := byKey[hookPageKey{path: path, url: url}]
		switch {
		case ok:
		case url != "" && sentURLs[url]:
			// The url names another page sent to the hook, so path and url
			// disagree on the page: no fallback to path (issue #1391).
			return nil, fmt.Errorf("an entry for %s has url %s, which is another page's: give each entry the path and url of the page it is for", path, url)
		case len(candidates) == 1:
			i = candidates[0]
		case url == "":
			return nil, fmt.Errorf("an entry for %s has no url, and %d pages have that path: give each entry the url of the page it is for", path, len(candidates))
		default:
			return nil, fmt.Errorf("an entry for %s has url %s, which no page with that path has, and %d pages have that path: give each entry the url of the page it is for", path, url, len(candidates))
		}
		if taken[i] {
			return nil, fmt.Errorf("two entries are for the page %s (%s): give each page sent to the hook one entry", pages[i].RelPath, pages[i].URL)
		}
		taken[i] = true
		matches[n] = i
	}
	return matches, nil
}

// pagePayloadKeys returns the path and url of each page in an
// onContentLoaded payload.
func pagePayloadKeys(payload []plugin.HookPagePayload) []hookPageKey {
	keys := make([]hookPageKey, len(payload))
	for i, p := range payload {
		keys[i] = hookPageKey{path: p.Path, url: p.URL}
	}
	return keys
}

// cascadePayloadKeys returns the path and url of each page in an
// onDataCascadeReady payload.
func cascadePayloadKeys(payload []plugin.HookCascadePayload) []hookPageKey {
	keys := make([]hookPageKey, len(payload))
	for i, p := range payload {
		keys[i] = hookPageKey{path: p.Path, url: p.URL}
	}
	return keys
}

// applyContentLoadedEntry applies one onContentLoaded entry to its page:
// its front matter, merged in, and its html.
func applyContentLoadedEntry(page *content.Page, entry interface{}) {
	m, ok := toGoMap(entry)
	if !ok {
		return
	}
	if fm, ok := toGoMap(m["frontMatter"]); ok {
		for k, v := range fm {
			page.FrontMatter[k] = v
		}
	}
	if htmlStr, ok := m["html"].(string); ok {
		page.SetRenderedBody([]byte(htmlStr))
	}
}

// applyCascadeEntry applies one onDataCascadeReady entry to its page: its
// data, merged into the page's front matter.
func applyCascadeEntry(page *content.Page, entry interface{}) {
	m, ok := toGoMap(entry)
	if !ok {
		return
	}
	if data, ok := toGoMap(m["data"]); ok {
		for k, v := range data {
			page.FrontMatter[k] = v
		}
	}
}

// virtualPageFromMap creates a Page from a plugin-returned map with path, url, frontMatter,
// and html fields. Only sets RenderedBody from html — callers must populate Content/Body
// if the page needs to flow through the markdown renderer.
func virtualPageFromMap(m map[string]interface{}) (*content.Page, error) {
	path, _ := m["path"].(string)
	url, _ := m["url"].(string)
	if path == "" || url == "" {
		return nil, fmt.Errorf("virtual page must have both path and url fields")
	}
	fm, _ := m["frontMatter"].(map[string]interface{})
	if fm == nil {
		fm = make(map[string]interface{})
	}
	htmlBody, _ := m["html"].(string)
	page := &content.Page{
		RelPath:      path,
		URL:          url,
		FrontMatter:  fm,
		RenderedBody: []byte(htmlBody),
	}
	if layout, ok := fm["layout"]; ok {
		if s, ok := layout.(string); ok {
			page.Layout = s
		}
	}
	// A date in frontMatter is the page's date, as for a file page, so it
	// sorts in taxonomy terms (issue #1418).
	page.Date = content.ParseDate(fm["date"])
	// The plugin's frontMatter is the page's own, so its summary is the
	// page's Summary, like a parsed page's (issue #1267).
	if s, ok := fm["summary"].(string); ok {
		page.Summary = s
	}
	return page, nil
}

// fireContentTransformedHooks fires onContentTransformed once per page
// with a page object payload containing html, toc, path, url, and frontMatter.
// Applies returned modifications back to page fields. When buildCache is
// non-nil, extracts addDependencies from return values and tracks them
// in the cache (issue #1100).
func fireContentTransformedHooks(pages []*content.Page, hooks *plugin.HookRegistry, buildCache ...*cache.Cache) error {
	if !hooks.HasHooks(plugin.OnContentTransformed) {
		return nil
	}
	scope := computeUnionScope(hooks.ScopeFor(plugin.OnContentTransformed))
	if scope != nil && scope.Pages.Mode == plugin.PagesScopeNone && scope.Pages.Explicit {
		return nil
	}
	wantsHTML := scope == nil || scope.WantsField("html")
	for _, page := range pages {
		if scope != nil && scope.Pages.Mode == plugin.PagesScopeGlob {
			if !matchPageGlob(scope.Pages.Glob, page.URL) {
				continue
			}
		}
		payload := plugin.HookTransformPayload{
			Path: page.RelPath,
			URL:  page.URL,
		}
		if scope == nil || scope.WantsField("frontMatter") {
			payload.FrontMatter = convertedFrontMatter(page)
		}
		if wantsHTML {
			payload.HTML = page.HTML()
		}
		if scope == nil || scope.WantsField("toc") {
			payload.TOC = page.TOC
		}

		// html is required from every hook exactly when it is applied back
		// below — the same predicate, so the two cannot drift (issue #1179).
		validate := hookReturnValidator(wantsHTML, func(int) *content.Page { return page })
		result, err := hooks.RunWithTimeoutValidated(plugin.OnContentTransformed, payload, validate)
		if err != nil {
			return &builderr.Error{Page: pageFile(page), Err: fmt.Errorf("plugin hook onContentTransformed (%s): %w", page.RelPath, err)}
		}

		if modified, ok := toGoMap(result); ok {
			if wantsHTML {
				if html, ok := modified["html"].(string); ok {
					page.SetRenderedHTML(html)
				}
			}
			if scope == nil || scope.WantsField("toc") {
				if tocSlice, ok := modified["toc"].([]interface{}); ok {
					page.TOC = deserializeTOC(tocSlice)
				}
			}
			// frontMatter is read-only context for onContentTransformed —
			// the pipeline does not apply frontMatter back from the return
			// value, consistent with onPageRendered and onFormatRendered
			// (issue #1185, #1201).
			if len(buildCache) > 0 && buildCache[0] != nil {
				extractAddDependencies(modified, page.RelPath, buildCache[0])
			}
		}
	}
	return nil
}

// hookReturnValidator enforces the return contract on a raw-chained event
// (issue #1179): each hook's return must be an object — a
// map[string]interface{} from QuickJS or an *ordered.Map from Node and WASM
// — and must carry html as a string when requireHTML. It runs on every
// hook's return before the next hook sees it, so the error names the plugin
// that returned the value rather than the one that would have crashed on
// it. pageAt maps the runner's payload index to its page.
func hookReturnValidator(requireHTML bool, pageAt func(int) *content.Page) plugin.HookResultValidator {
	return func(source string, index int, result interface{}) error {
		page := hookPageLabel(pageAt(index))
		html, isObject, present := hookReturnField(result, "html")
		if !isObject {
			remedy := "return the page object (return page;)"
			if requireHTML {
				remedy = `return the page object with its "html" (page.html = ...; return page;)`
			}
			return fmt.Errorf("plugin %q returned %s for %s, not the page object — %s",
				source, describeHookValue(result), page, remedy)
		}
		if !requireHTML {
			return nil
		}
		if !present {
			return fmt.Errorf(`plugin %q returned no "html" for %s — return the page object (return page;)`,
				source, page)
		}
		if _, ok := html.(string); !ok {
			return fmt.Errorf(`plugin %q returned "html" as %s for %s — page.html must be a string`,
				source, describeHookValue(html), page)
		}
		return nil
	}
}

// hookReturnField reads key from a hook's return without converting it.
// Validation runs on every hook and every page, so an *ordered.Map is read
// in place rather than copied through ToGoMap.
func hookReturnField(result interface{}, key string) (value interface{}, isObject, present bool) {
	switch m := result.(type) {
	case map[string]interface{}:
		value, present = m[key]
		return value, true, present
	case *ordered.Map:
		value, present = m.GetValue(key)
		return value, true, present
	default:
		return nil, false, false
	}
}

// hookPageLabel identifies a page in a hook error: its URL, or its source
// path when it has none.
func hookPageLabel(page *content.Page) string {
	if page == nil {
		return "unknown page"
	}
	if page.URL != "" {
		return page.URL
	}
	return page.RelPath
}

// describeHookValue names a returned value in the plugin author's terms —
// JavaScript ones, since that is what they wrote — rather than Go types.
func describeHookValue(v interface{}) string {
	if v == nil {
		return "nothing"
	}
	switch reflect.ValueOf(v).Kind() {
	case reflect.String:
		return "a string"
	case reflect.Bool:
		return "a boolean"
	case reflect.Slice, reflect.Array:
		return "an array"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Map, reflect.Struct, reflect.Pointer:
		return "an object"
	default:
		return fmt.Sprintf("a %T", v)
	}
}

func deserializeTOC(items []interface{}) []content.TOCEntry {
	var entries []content.TOCEntry
	for _, item := range items {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		id, _ := entry["id"].(string)
		text, _ := entry["text"].(string)
		level := 0
		switch v := entry["level"].(type) {
		case int:
			level = v
		case float64:
			level = int(v)
		}
		tocEntry := content.TOCEntry{ID: id, Text: text, Level: level}
		if children, ok := entry["children"].([]interface{}); ok {
			tocEntry.Children = deserializeTOC(children)
		}
		entries = append(entries, tocEntry)
	}
	return entries
}

// knownPagesReadyKeys are keys recognized in the onPagesReady return map.
var knownPagesReadyKeys = map[string]bool{
	"pages":    true,
	"addPages": true,
	"siteData": true,
}

func runOnPagesReady(pages []*content.Page, ps *PipelineState) ([]*content.Page, error) {
	unionScope := computeUnionScope(ps.Hooks.ScopeFor(plugin.OnPagesReady))

	urlIndex := make(map[string]string, len(pages))
	for _, p := range pages {
		if p.URL != "" {
			urlIndex[p.URL] = p.RelPath
		}
	}

	// A page a hook adds records that hook's plugin file as its origin, the
	// file to edit to change it (issue #1557).
	hookFiles := ps.Hooks.FilesFor(plugin.OnPagesReady)

	err := ps.Hooks.RunEachWithTimeout(plugin.OnPagesReady,
		func(_ int, _ *plugin.HookScope) interface{} {
			return buildPagesReadyPayload(pages, unionScope, ps.SiteData)
		},
		func(i int, _ *plugin.HookScope, result interface{}) error {
			resultMap, ok := toGoMap(result)
			if !ok {
				return nil
			}

			pagesArr, pagesOK := resultMap["pages"].([]interface{})
			addPagesRaw, addPagesExists := resultMap["addPages"]
			addPagesExists = addPagesExists && addPagesRaw != nil

			if pagesOK && addPagesExists {
				return fmt.Errorf("returned both 'pages' and 'addPages' — use one or the other")
			}

			if pagesOK {
				preHookCount := len(pages)
				if len(pagesArr) < preHookCount {
					return fmt.Errorf("returned %d pages but input had %d — plugins must not remove pages", len(pagesArr), preHookCount)
				}
				for j := preHookCount; j < len(pagesArr); j++ {
					vp, err := extractVirtualPage(pagesArr[j], j-preHookCount)
					if err != nil {
						return err
					}
					if existingPath, ok := urlIndex[vp.URL]; ok {
						return fmt.Errorf("virtual page URL %q collides with existing page %s", vp.URL, existingPath)
					}
					urlIndex[vp.URL] = vp.RelPath
					vp.Origin = hookFiles[i]
					pages = append(pages, vp)
				}
				return nil
			}

			if addPagesExists {
				addPagesArr, ok := addPagesRaw.([]interface{})
				if !ok {
					return fmt.Errorf("addPages must be an array, got %T", addPagesRaw)
				}
				for j, entry := range addPagesArr {
					vp, err := extractVirtualPage(entry, j)
					if err != nil {
						return err
					}
					if existingPath, ok := urlIndex[vp.URL]; ok {
						return fmt.Errorf("virtual page URL %q collides with existing page %s", vp.URL, existingPath)
					}
					urlIndex[vp.URL] = vp.RelPath
					vp.Origin = hookFiles[i]
					pages = append(pages, vp)
				}
				return nil
			}

			for key := range resultMap {
				if !knownPagesReadyKeys[key] {
					return fmt.Errorf("returned unrecognized shape — expected \"pages\" or \"addPages\"")
				}
			}
			return nil
		},
	)
	if err != nil {
		return nil, fmt.Errorf("plugin hook onPagesReady: %w", err)
	}

	return pages, nil
}

func extractVirtualPage(raw interface{}, index int) (*content.Page, error) {
	pageMap, ok := toGoMap(raw)
	if !ok {
		return nil, fmt.Errorf("virtual page %d: expected map, got %T", index, raw)
	}
	vp, err := virtualPageFromMap(pageMap)
	if err != nil {
		return nil, fmt.Errorf("virtual page %d: %w", index, err)
	}
	if rawContent, ok := pageMap["content"].(string); ok {
		vp.Content = []byte(rawContent)
		vp.Body = []byte(rawContent)
	}
	if depsRaw, ok := pageMap["dependencies"]; ok {
		depsArr, ok := depsRaw.([]interface{})
		if !ok {
			return nil, fmt.Errorf("dependencies must be an array, got %T", depsRaw)
		}
		deps := make([]string, 0, len(depsArr))
		for i, d := range depsArr {
			s, ok := d.(string)
			if !ok {
				return nil, fmt.Errorf("dependencies[%d] must be a string, got %T", i, d)
			}
			cleaned := filepath.ToSlash(filepath.Clean(s))
			if cleaned == "" || cleaned == "." {
				return nil, fmt.Errorf("dependencies[%d]: empty or current-directory path", i)
			}
			if filepath.IsAbs(s) {
				return nil, fmt.Errorf("dependencies[%d]: absolute paths not allowed (%q)", i, s)
			}
			if strings.HasPrefix(cleaned, "../") || cleaned == ".." {
				return nil, fmt.Errorf("dependencies[%d]: path escapes project root (%q)", i, s)
			}
			deps = append(deps, cleaned)
		}
		vp.Dependencies = deps
	}
	return vp, nil
}

func buildPagesReadyPayload(pages []*content.Page, scope *plugin.HookScope, siteData map[string]interface{}) plugin.HookPagesReadyPayload {
	var serialized []plugin.HookPagePayload
	if scope == nil || scope.Pages.Mode != plugin.PagesScopeNone {
		serialized = make([]plugin.HookPagePayload, len(pages))
		for i, page := range pages {
			p := plugin.HookPagePayload{
				Path: page.RelPath,
				URL:  page.URL,
			}
			if scope == nil || scope.WantsField("frontMatter") {
				p.FrontMatter = convertedFrontMatter(page)
			}
			if scope == nil || scope.WantsField("content") {
				p.Content = string(page.Body)
			}
			serialized[i] = p
		}
	}

	payload := plugin.HookPagesReadyPayload{
		Pages: serialized,
	}

	if scope == nil || scope.Data == nil || scope.WantsAllData() {
		payload.SiteData = siteData
	} else if len(scope.Data) > 0 {
		filtered := make(map[string]interface{})
		for _, key := range scope.Data {
			if v, ok := siteData[key]; ok {
				filtered[key] = v
			}
		}
		payload.SiteData = filtered
	}

	return payload
}

// buildPageRenderedPayload constructs the onPageRendered hook payload for a page.
func buildPageRenderedPayload(page *content.Page) plugin.HookRenderedPayload {
	fm := convertedFrontMatter(page)
	if fm == nil {
		fm = map[string]interface{}{}
	}
	return plugin.HookRenderedPayload{
		HTML:        page.HTML(),
		FrontMatter: fm,
		URL:         page.URL,
		Path:        page.RelPath,
	}
}

// extractAddDependencies extracts the addDependencies array from a hook
// result map and tracks each valid path in the build cache (issue #1100).
// Non-array values are ignored with a warning. Non-string entries within
// the array are filtered out with a warning.
func extractAddDependencies(resultMap map[string]interface{}, pageRelPath string, buildCache *cache.Cache) {
	raw, exists := resultMap["addDependencies"]
	if !exists {
		return
	}
	arr, ok := raw.([]interface{})
	if !ok {
		log.Printf("warning: addDependencies for %s: expected array, got %T — ignoring", pageRelPath, raw)
		return
	}
	for _, entry := range arr {
		if depPath, ok := entry.(string); ok {
			buildCache.TrackDependency(pageRelPath, filepath.ToSlash(filepath.Clean(depPath)))
		} else {
			log.Printf("warning: addDependencies for %s: non-string entry %T — skipping", pageRelPath, entry)
		}
	}
}

// buildFormatRenderedPayload constructs the onFormatRendered hook payload for a
// single non-HTML format body (issue #1102). The caller pre-converts
// front matter once per page and passes it in to avoid repeated
// conversion across hooks × formats.
func buildFormatRenderedPayload(page *content.Page, format, body string, fm map[string]interface{}) plugin.HookFormatRenderedPayload {
	return plugin.HookFormatRenderedPayload{
		Format:      format,
		Content:     body,
		URL:         page.URL,
		Path:        page.RelPath,
		FrontMatter: fm,
	}
}

// extractFormatRenderedContent extracts the content field from an onFormatRendered
// hook result. Only the content field is mutable; format, url, path, and frontMatter
// are read-only (issue #1102).
func extractFormatRenderedContent(result interface{}) (string, bool) {
	if m, ok := toGoMap(result); ok {
		c, ok := m["content"].(string)
		return c, ok
	}
	return "", false
}

// pageHasHTMLOutput returns true if the page's Outputs includes "html" or is empty
// (empty defaults to HTML).
func pageHasHTMLOutput(page *content.Page) bool {
	if len(page.Outputs) == 0 {
		return true
	}
	for _, o := range page.Outputs {
		if o == "html" {
			return true
		}
	}
	return false
}

// pageHasNonHTMLOutput returns true if the page's Outputs includes at least one
// non-HTML format (e.g., "json", "xml").
func pageHasNonHTMLOutput(page *content.Page) bool {
	for _, o := range page.Outputs {
		if o != "html" {
			return true
		}
	}
	return false
}

// dispatchPostRenderHooks fires onPageRendered and onFormatRendered hooks,
// then applies the single-format writeback for non-HTML pages.
//
// reporter controls progress output (nil = silent, used by Build but not
// BuildIncremental). handleErr determines error semantics: Build returns the
// error (fatal), BuildIncremental logs a warning and returns nil.
func dispatchPostRenderHooks(
	pages []*content.Page,
	hooks *plugin.HookRegistry,
	buildCache *cache.Cache,
	reporter ProgressReporter,
	handleErr func(error) error,
) error {
	if hooks != nil && hooks.HasHooks(plugin.OnPageRendered) {
		var htmlPages []*content.Page
		for _, page := range pages {
			if pageHasHTMLOutput(page) {
				htmlPages = append(htmlPages, page)
			}
		}
		if len(htmlPages) > 0 {
			reportStartStage(reporter, "Transforms", len(htmlPages))
			payloads := make([]interface{}, len(htmlPages))
			for i, page := range htmlPages {
				payloads[i] = buildPageRenderedPayload(page)
			}
			var progressFn plugin.BatchProgressFunc
			if reporter != nil {
				var mu sync.Mutex
				var highWater int
				progressFn = func(completed, total int) {
					mu.Lock()
					if completed > highWater {
						highWater = completed
						reportUpdate(reporter, completed, "", 0)
					}
					mu.Unlock()
				}
			}
			// html is always applied back on onPageRendered, so always
			// required (issue #1179).
			validate := hookReturnValidator(true, func(i int) *content.Page { return htmlPages[i] })
			results, err := hooks.RunBatchWithProgressValidated(plugin.OnPageRendered, payloads, progressFn, validate)
			if err != nil {
				if err := handleErr(fmt.Errorf("plugin hook onPageRendered: %w", err)); err != nil {
					return err
				}
			} else {
				for i, result := range results {
					// Every hook's return was validated in the chain. A result
					// that is not a map here is the original payload, kept
					// because every hook timed out — nothing to apply back.
					if m, ok := toGoMap(result); ok {
						if html, ok := m["html"].(string); ok {
							htmlPages[i].SetRenderedHTML(html)
						}
						extractAddDependencies(m, htmlPages[i].RelPath, buildCache)
					}
				}
			}
			reportEndStage(reporter)
		}
	}

	if hooks != nil && hooks.HasHooks(plugin.OnFormatRendered) {
		for _, page := range pages {
			if len(page.FormatBodies) == 0 {
				continue
			}
			fm := convertedFrontMatter(page)
			if fm == nil {
				fm = map[string]interface{}{}
			}
			for _, format := range page.Outputs {
				if format == "html" {
					continue
				}
				body, ok := page.FormatBodies[format]
				if !ok {
					continue
				}
				currentContent := string(body)
				hookErr := hooks.RunEachWithTimeout(plugin.OnFormatRendered,
					func(_ int, _ *plugin.HookScope) interface{} {
						return buildFormatRenderedPayload(page, format, currentContent, fm)
					},
					func(_ int, _ *plugin.HookScope, result interface{}) error {
						if c, ok := extractFormatRenderedContent(result); ok {
							currentContent = c
						}
						return nil
					},
				)
				if hookErr != nil {
					if err := handleErr(&builderr.Error{Page: pageFile(page), Err: fmt.Errorf("plugin hook onFormatRendered (%s, %s): %w", page.RelPath, format, hookErr)}); err != nil {
						return err
					}
				}
				page.FormatBodies[format] = []byte(currentContent)
			}
		}
	}

	for _, page := range pages {
		if !pageHasHTMLOutput(page) && len(page.FormatBodies) == 1 {
			for _, body := range page.FormatBodies {
				page.SetRenderedBody(body)
			}
		}
	}

	return nil
}

// applyDataFetched writes what an onDataFetched hook returned back to
// siteData.
func applyDataFetched(siteData map[string]interface{}, result interface{}) {
	switch modified := result.(type) {
	case map[string]interface{}:
		for k, v := range modified {
			siteData[k] = v
		}
	case *ordered.Map:
		for _, entry := range modified.Entries() {
			siteData[entry.Key] = entry.Value
		}
	}
}

// afterValidationPayload is what an onAfterValidation hook gets.
func afterValidationPayload(claims []validation.OutputPathEntry, siteData map[string]interface{}) map[string]interface{} {
	paths := make([]string, len(claims))
	for i, e := range claims {
		paths[i] = e.Path
	}
	return map[string]interface{}{
		"outputPaths": paths,
		"cascade":     siteData,
	}
}

// runAfterValidation runs onAfterValidation and returns site.data with what the
// hooks changed. Only templates read that. siteData stays as it was: pages and
// pagination have used it by then, and plugins have it as alloy.data. After an
// error, the result has the changes of the hooks that ran before it.
func runAfterValidation(hooks *plugin.HookRegistry, claims []validation.OutputPathEntry, siteData map[string]interface{}, dataFileKeys map[string]bool) (map[string]interface{}, error) {
	if hooks == nil || !hooks.HasHooks(plugin.OnAfterValidation) {
		return siteData, nil
	}
	changed := make(map[string]interface{}, len(siteData))
	for k, v := range siteData {
		changed[k] = v
	}
	err := hooks.RunEachWithTimeout(plugin.OnAfterValidation,
		func(_ int, _ *plugin.HookScope) interface{} {
			return afterValidationPayload(claims, changed)
		},
		func(_ int, _ *plugin.HookScope, result interface{}) error {
			return applyAfterValidation(changed, result)
		},
	)
	// A key onDataFetched added is still not a data file's here.
	markDataOrigins(changed, dataFileKeys)
	return changed, err
}

// applyAfterValidation writes the cascade an onAfterValidation hook returned
// back to siteData.
func applyAfterValidation(siteData map[string]interface{}, result interface{}) error {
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
	// Read cascade from the result as it came back, not from resultMap:
	// toGoMap turns every object in it into a Go map, which has no key order
	// (issue #1401).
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
}

// topLevelKeys returns the set of keys in data.
func topLevelKeys(data map[string]interface{}) map[string]bool {
	keys := make(map[string]bool, len(data))
	for k := range data {
		keys[k] = true
	}
	return keys
}

// markDataOrigins makes each top-level entry of siteData read size and
// first by where it came from, after onDataFetched or onAfterValidation
// wrote a hook's result back (issue #1396). A data file's entry reads them
// as a data file does, at every depth, even if the hook changed it. Every
// other entry, a source or a key a hook added, lets its own size and first
// keys win, as a source does without a hook.
func markDataOrigins(siteData map[string]interface{}, dataFileKeys map[string]bool) {
	for k, v := range siteData {
		if dataFileKeys[k] {
			siteData[k] = ordered.DataFileValue(v)
		} else {
			siteData[k] = ordered.OwnKeysFirst(v)
		}
	}
}
