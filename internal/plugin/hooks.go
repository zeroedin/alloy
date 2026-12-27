package plugin

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/ordered"
)

// HookName identifies a lifecycle event.
type HookName string

const (
	OnConfig             HookName = "onConfig"
	OnBeforeValidation   HookName = "onBeforeValidation"
	OnAfterValidation    HookName = "onAfterValidation"
	OnDataFetched        HookName = "onDataFetched"
	OnDataCascadeReady   HookName = "onDataCascadeReady"
	OnPagesReady         HookName = "onPagesReady"
	OnContentLoaded      HookName = "onContentLoaded"
	OnContentTransformed HookName = "onContentTransformed"
	OnPageRendered       HookName = "onPageRendered"
	OnFormatRendered     HookName = "onFormatRendered"
	OnAssetProcess       HookName = "onAssetProcess"
	OnBuildComplete      HookName = "onBuildComplete"
	OnDevServerStart     HookName = "onDevServerStart"
	OnFileChanged        HookName = "onFileChanged"
)

// HookFunc processes a hook payload and returns a (potentially modified) result.
// The context carries the per-hook timeout deadline for cooperative cancellation.
type HookFunc func(ctx context.Context, payload interface{}) (interface{}, error)

// BatchProgressFunc is called after each item is dispatched during batch hook
// execution (including timed-out items), reporting the running count and total.
type BatchProgressFunc func(completed, total int)

// BatchHookFunc processes multiple payloads in a single call, returning one
// result per input. Used by subprocess plugins to distribute work across
// multiple worker processes. The onProgress callback, when non-nil, is called
// after each item completes.
type BatchHookFunc func(ctx context.Context, payloads []interface{}, onProgress BatchProgressFunc) ([]interface{}, error)

// PagesScopeMode determines how pages are filtered for a hook.
type PagesScopeMode int

const (
	PagesScopeNone     PagesScopeMode = iota // skip pages entirely
	PagesScopeAll                            // send all pages
	PagesScopeGlob                           // filter by path glob
	PagesScopeTaxonomy                       // filter by taxonomy terms
)

// PagesScope controls which pages a hook receives.
type PagesScope struct {
	Mode       PagesScopeMode
	Glob       string              // path pattern when Mode == PagesScopeGlob
	Taxonomies map[string][]string // taxonomy → terms when Mode == PagesScopeTaxonomy
	Explicit   bool                // true when the plugin explicitly set a pages value
}

// HookScope declares what data subset a plugin hook needs.
type HookScope struct {
	Data       []string   `json:"data"` // siteData keys; nil = omit, ["*"] = all
	Pages      PagesScope // page filtering mode
	PageFields []string   `json:"pageFields"` // per-page fields; nil = all
}

// HookRegistration pairs a hook name with its priority and optional scope.
type HookRegistration struct {
	Name     string
	Priority int
	Scope    *HookScope
}

type priorityHook struct {
	fn       HookFunc
	batchFn  BatchHookFunc // optional batch-capable variant
	priority int
	index    int        // registration order for stable sort
	scope    *HookScope // nil = unscoped (full payload)
	source   string     // plugin that registered it, for error messages
	file     string     // that plugin's file, from the project root; "" for a built-in hook
}

// BuiltinHookSource names hooks registered directly from Go rather than by a
// plugin, so an error about one never reads `plugin ""` (issue #1179).
const BuiltinHookSource = "built-in"

// HookResultValidator checks one hook's return before it is handed to the
// next hook in a chain (issue #1179). source is the plugin that registered
// the hook, index is the position of the payload in the dispatched batch (0
// for a single payload), and result is what the hook returned. A non-nil
// error stops the chain and is returned as the hook's own error.
type HookResultValidator func(source string, index int, result interface{}) error

// HookRegistry manages lifecycle hook registrations and execution.
type HookRegistry struct {
	hooks    map[HookName][]priorityHook
	timeout  int // per-hook timeout in milliseconds (default 5000)
	mu       sync.Mutex
	warnings []string
	nextIdx  int // monotonic counter for registration order
}

// NewHookRegistry creates an empty hook registry with a default timeout of 5000ms.
func NewHookRegistry() *HookRegistry {
	return &HookRegistry{
		hooks:   make(map[HookName][]priorityHook),
		timeout: 5000,
	}
}

// SetTimeout configures the per-hook execution timeout in milliseconds.
func (r *HookRegistry) SetTimeout(ms int) {
	r.timeout = ms
}

// Timeout returns the current per-hook timeout in milliseconds.
func (r *HookRegistry) Timeout() int {
	return r.timeout
}

// Warnings returns warnings from hook execution (e.g., timeouts) and plugin loading (e.g., duplicate registrations).
func (r *HookRegistry) Warnings() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.warnings))
	copy(out, r.warnings)
	return out
}

func (r *HookRegistry) addWarning(msg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.warnings = append(r.warnings, msg)
}

// failed adds the event and the file of the plugin that registered h to err,
// an error from h.
func (h priorityHook) failed(event HookName, err error) error {
	return &builderr.Error{
		Stage: builderr.StageHook,
		Hook:  string(event),
		File:  h.file,
		Err:   err,
	}
}

// HasHooks returns true if any hooks are registered for the given event.
func (r *HookRegistry) HasHooks(event HookName) bool {
	return len(r.hooks[event]) > 0
}

// Register adds a hook function for the given event with default priority (50).
func (r *HookRegistry) Register(event HookName, fn HookFunc) {
	r.RegisterWithPriority(event, fn, 50)
}

// insertHook adds a priorityHook into the event's slice in sorted order.
func (r *HookRegistry) insertHook(event HookName, h priorityHook) {
	h.index = r.nextIdx
	r.nextIdx++
	hooks := r.hooks[event]
	i := sort.Search(len(hooks), func(i int) bool {
		return hooks[i].priority > h.priority || (hooks[i].priority == h.priority && hooks[i].index > h.index)
	})
	hooks = append(hooks, priorityHook{})
	copy(hooks[i+1:], hooks[i:])
	hooks[i] = h
	r.hooks[event] = hooks
}

// RegisterBatchWithPriority adds a hook with both single and batch dispatch functions.
// The batch function is used by RunBatchWithTimeout to distribute work across workers.
func (r *HookRegistry) RegisterBatchWithPriority(event HookName, fn HookFunc, batchFn BatchHookFunc, priority int) {
	r.RegisterSourced(event, BuiltinHookSource, "", fn, batchFn, nil, priority)
}

// RegisterWithPriority adds a hook function for the given event with explicit priority.
// Lower priority runs first. Hooks with the same priority preserve registration order.
func (r *HookRegistry) RegisterWithPriority(event HookName, fn HookFunc, priority int) {
	r.RegisterSourced(event, BuiltinHookSource, "", fn, nil, nil, priority)
}

// RegisterWithOptions adds a hook with scope and explicit priority.
func (r *HookRegistry) RegisterWithOptions(event HookName, fn HookFunc, scope HookScope, priority int) {
	r.RegisterSourced(event, BuiltinHookSource, "", fn, nil, &scope, priority)
}

// RegisterBatchWithOptions adds a batch-capable hook with scope and explicit priority.
func (r *HookRegistry) RegisterBatchWithOptions(event HookName, singleFn HookFunc, batchFn BatchHookFunc, scope HookScope, priority int) {
	r.RegisterSourced(event, BuiltinHookSource, "", singleFn, batchFn, &scope, priority)
}

// RegisterSourced adds a hook and records which plugin registered it, so a
// malformed return can be blamed on the right plugin (issue #1179), and that
// plugin's file, which its name alone can't tell: inject.js and inject.ts are
// both named inject (issue #1557). batchFn and scope may be nil.
func (r *HookRegistry) RegisterSourced(event HookName, source, file string, fn HookFunc, batchFn BatchHookFunc, scope *HookScope, priority int) {
	r.insertHook(event, priorityHook{fn: fn, batchFn: batchFn, priority: priority, scope: scope, source: source, file: file})
}

// ScopeFor returns the scope for each hook registered on the event, in priority order.
// Returns nil when no hooks are registered. Entries are nil for unscoped hooks.
func (r *HookRegistry) ScopeFor(event HookName) []*HookScope {
	hooks := r.hooks[event]
	if len(hooks) == 0 {
		return nil
	}
	scopes := make([]*HookScope, len(hooks))
	for i, h := range hooks {
		scopes[i] = h.scope
	}
	return scopes
}

// FilesFor returns the file of the plugin that registered each hook on the
// event, from the project root with forward slashes, in priority order, the
// order RunEachWithTimeout calls them in. A hook registered without a file
// gives its source instead. Returns nil when no hooks are registered.
func (r *HookRegistry) FilesFor(event HookName) []string {
	hooks := r.hooks[event]
	if len(hooks) == 0 {
		return nil
	}
	files := make([]string, len(hooks))
	for i, h := range hooks {
		files[i] = h.file
		if h.file == "" {
			files[i] = h.source
		}
	}
	return files
}

// pagelessHooks are hooks whose payload does not contain pages.
var pagelessHooks = map[HookName]bool{
	OnConfig:           true,
	OnBeforeValidation: true,
	OnAfterValidation:  true,
	OnDataFetched:      true,
	OnAssetProcess:     true,
	OnBuildComplete:    true,
	OnDevServerStart:   true,
	OnFileChanged:      true,
}

// preTaxonomyHooks fire before taxonomy indices are built.
var preTaxonomyHooks = map[HookName]bool{
	OnPagesReady: true,
}

// WantsField returns true if name is in PageFields, or PageFields is nil or contains "*".
func (s *HookScope) WantsField(name string) bool {
	if s.PageFields == nil {
		return true
	}
	for _, f := range s.PageFields {
		if f == "*" || f == name {
			return true
		}
	}
	return false
}

// WantsAllData returns true if Data contains "*".
func (s *HookScope) WantsAllData() bool {
	for _, d := range s.Data {
		if d == "*" {
			return true
		}
	}
	return false
}

// ValidateScope checks that a scope is valid for the given hook event.
func ValidateScope(event HookName, scope HookScope) error {
	if scope.Pages.Mode == PagesScopeNone {
		return nil
	}
	if pagelessHooks[event] {
		return fmt.Errorf("hook %s does not receive pages — pages scope is not supported", event)
	}
	if scope.Pages.Mode == PagesScopeTaxonomy && preTaxonomyHooks[event] {
		return fmt.Errorf("hook %s fires before taxonomy indices are built — taxonomy filtering is not supported", event)
	}
	return nil
}

// parseScopeMap builds a HookScope directly from a Go map without JSON serialization.
// Handles the same polymorphic pages field as parseScopeJSON.
func parseScopeMap(m map[string]interface{}) (*HookScope, error) {
	scope := &HookScope{}

	if raw, exists := m["data"]; exists && raw != nil {
		data, ok := raw.([]interface{})
		if !ok {
			return nil, fmt.Errorf("data: expected array, got %T", raw)
		}
		scope.Data = make([]string, 0, len(data))
		for _, d := range data {
			s, ok := d.(string)
			if !ok {
				return nil, fmt.Errorf("data: expected string element, got %T", d)
			}
			scope.Data = append(scope.Data, s)
		}
	}

	if raw, exists := m["pageFields"]; exists && raw != nil {
		pf, ok := raw.([]interface{})
		if !ok {
			return nil, fmt.Errorf("pageFields: expected array, got %T", raw)
		}
		scope.PageFields = make([]string, 0, len(pf))
		for _, f := range pf {
			s, ok := f.(string)
			if !ok {
				return nil, fmt.Errorf("pageFields: expected string element, got %T", f)
			}
			scope.PageFields = append(scope.PageFields, s)
		}
	}

	switch v := m["pages"].(type) {
	case bool:
		scope.Pages.Explicit = true
		if v {
			scope.Pages.Mode = PagesScopeAll
		} else {
			scope.Pages.Mode = PagesScopeNone
		}
	case string:
		scope.Pages.Explicit = true
		if v == "**" {
			scope.Pages.Mode = PagesScopeAll
		} else {
			scope.Pages.Mode = PagesScopeGlob
			scope.Pages.Glob = v
		}
	case map[string]interface{}:
		scope.Pages.Explicit = true
		scope.Pages.Mode = PagesScopeTaxonomy
		scope.Pages.Taxonomies = make(map[string][]string)
		for k, val := range v {
			arr, ok := val.([]interface{})
			if !ok {
				return nil, fmt.Errorf("taxonomy %q: expected array of terms, got %T", k, val)
			}
			terms := make([]string, 0, len(arr))
			for _, item := range arr {
				if s, ok := item.(string); ok {
					terms = append(terms, s)
				} else {
					// Lenient: taxonomy values come from user content where non-string terms are a data quality issue, not a structural error.
					log.Printf("warning: taxonomy %q: ignoring non-string term %v (%T)", k, item, item)
				}
			}
			scope.Pages.Taxonomies[k] = terms
		}
	case nil:
		// Omitted pages defaults to None — plugins must explicitly opt in to page serialization
	default:
		return nil, fmt.Errorf("unsupported pages type %T — expected boolean, string, or object", m["pages"])
	}

	return scope, nil
}

// parseScopeJSON unmarshals a JSON scope string and delegates to parseScopeMap.
// Retained for the WASM plugin path which receives scope as a JSON string.
func parseScopeJSON(raw string) (*HookScope, error) {
	var m map[string]interface{}
	if err := jsonCodec.Unmarshal([]byte(raw), &m); err != nil {
		return nil, err
	}
	return parseScopeMap(m)
}

// Run executes all hooks for an event in priority order, chaining results.
// Context fields from the original payload are merged for chain carry-forward (issue #1216).
func (r *HookRegistry) Run(event HookName, payload interface{}) (interface{}, error) {
	hooks := r.hooks[event]
	current := payload
	cc := extractChainContext(payload, len(hooks))

	for _, h := range hooks {
		result, err := h.fn(context.Background(), current)
		if err != nil {
			return nil, err
		}
		if cc.has {
			injectChainContext(result, &cc)
		}
		current = result
	}
	return current, nil
}

// beforeHookResult, when set, runs just before each wait for a hook's
// result, with the hook's context and its result channel. It is nil in
// production. Tests set it to make the result and the time limit both
// ready before the wait, which a real build can't do on demand (issue
// #1447).
var beforeHookResult func(ctx context.Context, ch interface{})

// RunWithTimeout executes all hooks for an event with timeout enforcement.
// If a hook exceeds the timeout, its modifications are discarded (the pre-hook
// payload is kept), a warning is logged, and the build continues.
// Each hook receives a context with the timeout deadline for cooperative cancellation.
// Context fields (url, path, frontMatter) from the original payload are merged
// into hook results for chain carry-forward (issue #1216).
func (r *HookRegistry) RunWithTimeout(event HookName, payload interface{}) (interface{}, error) {
	return r.RunWithTimeoutValidated(event, payload, nil)
}

// RunWithTimeoutValidated is RunWithTimeout with validate run on each hook's
// return before it reaches the next hook (issue #1179). A nil validate
// behaves exactly as RunWithTimeout.
func (r *HookRegistry) RunWithTimeoutValidated(event HookName, payload interface{}, validate HookResultValidator) (interface{}, error) {
	hooks := r.hooks[event]
	current := payload
	cc := extractChainContext(payload, len(hooks))

	for _, h := range hooks {
		preHook := current
		timeout := time.Duration(r.timeout) * time.Millisecond
		ctx, cancel := context.WithTimeout(context.Background(), timeout)

		type hookResult struct {
			val interface{}
			err error
		}
		ch := make(chan hookReturn[hookResult], 1)
		go func() {
			result, err := h.fn(ctx, preHook)
			ch <- hookReturn[hookResult]{hookResult{result, err}, returnedLate(ctx)}
		}()

		if beforeHookResult != nil {
			beforeHookResult(ctx, ch)
		}
		res, ok := awaitHook(ctx, cancel, ch)
		if !ok {
			current = preHook
			if event == OnDevServerStart {
				r.warnSlowStart(h)
				continue
			}
			r.addWarning(fmt.Sprintf("hook timeout: %s exceeded %dms", string(event), r.timeout))
			continue
		}
		if res.err != nil {
			return nil, h.failed(event, res.err)
		}
		if validate != nil {
			if err := validate(h.source, 0, res.val); err != nil {
				return nil, h.failed(event, err)
			}
		}
		if cc.has {
			injectChainContext(res.val, &cc)
		}
		current = res.val
	}
	return current, nil
}

// warnSlowStart prints that h, an onDevServerStart hook, ran past its limit.
// It isn't kept with the other warnings: alloy dev prints those after a
// rebuild, and the first one can't start before the hook ends (issue #1721).
func (r *HookRegistry) warnSlowStart(h priorityHook) {
	waits := "; alloy dev waits until it ends"
	if filepath.Ext(h.file) == ".wasm" {
		waits = "" // nothing alloy dev does next needs a .wasm plugin to be free
	}
	log.Printf("warning: %s: %s ran past its limit of %dms (plugins.timeout)%s", h.file, OnDevServerStart, r.timeout, waits)
}

// hookReturn is what a hook's goroutine sends: the hook's result, and
// whether its deadline had passed when the hook returned (issue #1447).
type hookReturn[T any] struct {
	res  T
	late bool
}

// returnedLate reports whether ctx's deadline had passed when the hook
// returned, for its hookReturn. ctx.Err() stays nil until the deadline's
// timer fires, a moment after the deadline, so the time is checked too
// (issue #1447).
func returnedLate(ctx context.Context) bool {
	if ctx.Err() != nil {
		return true
	}
	deadline, ok := ctx.Deadline()
	return ok && !time.Now().Before(deadline)
}

// awaitHook waits for a hook's result on ch until ctx's deadline, then
// cancels ctx. ok is false when the hook hadn't returned by its deadline,
// or returned after it: a late result counts as a timeout, error or not.
// A result the hook returned in time is kept even when it is read after
// the deadline (issue #1447). When both cases of the select are ready, Go
// picks one at random, so the deadline case still takes a result already
// in ch, and the hook's own late mark decides.
func awaitHook[T any](ctx context.Context, cancel context.CancelFunc, ch <-chan hookReturn[T]) (res T, ok bool) {
	defer cancel()
	var got hookReturn[T]
	select {
	case got = <-ch:
	case <-ctx.Done():
		select {
		case got = <-ch:
		default:
			return res, false
		}
	}
	if got.late {
		return res, false
	}
	return got.res, true
}

// RunEachWithTimeout runs each hook for an event individually with timeout
// enforcement. Before each hook, payloadFn builds the per-hook payload
// (receiving the hook index and scope). After each hook, resultFn processes
// the result. If resultFn returns an error, execution stops. Timed-out hooks
// are skipped with a warning (resultFn is not called).
func (r *HookRegistry) RunEachWithTimeout(event HookName,
	payloadFn func(i int, scope *HookScope) interface{},
	resultFn func(i int, scope *HookScope, result interface{}) error,
) error {
	hooks := r.hooks[event]
	for i, h := range hooks {
		payload := payloadFn(i, h.scope)
		timeout := time.Duration(r.timeout) * time.Millisecond
		ctx, cancel := context.WithTimeout(context.Background(), timeout)

		type hookResult struct {
			val interface{}
			err error
		}
		ch := make(chan hookReturn[hookResult], 1)
		go func() {
			result, err := h.fn(ctx, payload)
			ch <- hookReturn[hookResult]{hookResult{result, err}, returnedLate(ctx)}
		}()

		if beforeHookResult != nil {
			beforeHookResult(ctx, ch)
		}
		res, ok := awaitHook(ctx, cancel, ch)
		if !ok {
			r.addWarning(fmt.Sprintf("hook timeout: %s exceeded %dms", string(event), r.timeout))
			continue
		}
		if res.err != nil {
			return h.failed(event, res.err)
		}
		if err := resultFn(i, h.scope, res.val); err != nil {
			return h.failed(event, err)
		}
	}
	return nil
}

// RunBatchWithTimeout dispatches multiple payloads through all hooks for an event.
// Hooks with a batchFn use batch dispatch (distributing across workers).
// Hooks without batchFn fall back to per-item dispatch with timeout enforcement.
// Batch timeout scales linearly with payload count (timeout × itemCount).
func (r *HookRegistry) RunBatchWithTimeout(event HookName, payloads []interface{}) ([]interface{}, error) {
	return r.RunBatchWithProgress(event, payloads, nil)
}

// RunBatchWithProgress is like RunBatchWithTimeout but accepts a progress
// callback that fires after each item completes during batch hook execution.
// Context fields (url, path, frontMatter) from the original payloads are
// merged into hook results for chain carry-forward (issue #1216).
func (r *HookRegistry) RunBatchWithProgress(event HookName, payloads []interface{}, onProgress BatchProgressFunc) ([]interface{}, error) {
	return r.RunBatchWithProgressValidated(event, payloads, onProgress, nil)
}

// RunBatchWithProgressValidated is RunBatchWithProgress with validate run on
// every item of each hook's return before it reaches the next hook (issue
// #1179). A nil validate behaves exactly as RunBatchWithProgress.
func (r *HookRegistry) RunBatchWithProgressValidated(event HookName, payloads []interface{}, onProgress BatchProgressFunc, validate HookResultValidator) ([]interface{}, error) {
	hooks := r.hooks[event]
	current := make([]interface{}, len(payloads))
	copy(current, payloads)

	contexts := make([]chainContext, len(payloads))
	if len(hooks) > 1 {
		for i, p := range payloads {
			contexts[i] = extractChainContext(p, 2)
		}
	}

	for _, h := range hooks {
		if len(current) == 0 {
			continue
		}
		if h.batchFn != nil {
			preHook := make([]interface{}, len(current))
			copy(preHook, current)
			itemCount := len(current)
			effectiveTimeout := r.timeout * itemCount
			timeout := time.Duration(effectiveTimeout) * time.Millisecond
			ctx, cancel := context.WithTimeout(context.Background(), timeout)

			itemProgress := onProgress
			if itemProgress == nil {
				itemProgress = func(int, int) {}
			}

			type batchResult struct {
				val []interface{}
				err error
			}
			ch := make(chan hookReturn[batchResult], 1)
			go func(input []interface{}) {
				result, err := h.batchFn(ctx, input, itemProgress)
				ch <- hookReturn[batchResult]{batchResult{result, err}, returnedLate(ctx)}
			}(current)

			if beforeHookResult != nil {
				beforeHookResult(ctx, ch)
			}
			res, ok := awaitHook(ctx, cancel, ch)
			if !ok {
				current = preHook
				r.addWarning(fmt.Sprintf("batch hook timeout: %s exceeded %dms for %d items",
					string(event), effectiveTimeout, itemCount))
				continue
			}
			if res.err != nil {
				return nil, h.failed(event, res.err)
			}
			if len(res.val) != itemCount {
				return nil, h.failed(event, fmt.Errorf("batch hook %s returned %d results for %d inputs",
					string(event), len(res.val), itemCount))
			}
			// Every item, not a sample: the malformed return may be any
			// page in the batch, and the error must name that page.
			if validate != nil {
				for i, v := range res.val {
					if err := validate(h.source, i, v); err != nil {
						return nil, h.failed(event, err)
					}
				}
			}
			for i := range contexts {
				if contexts[i].has && i < len(res.val) {
					injectChainContext(res.val[i], &contexts[i])
				}
			}
			current = res.val
		} else {
			for j, payload := range current {
				preItem := current[j]
				timeout := time.Duration(r.timeout) * time.Millisecond
				ctx, cancel := context.WithTimeout(context.Background(), timeout)

				type hookResult struct {
					val interface{}
					err error
				}
				ch := make(chan hookReturn[hookResult], 1)
				go func(input interface{}) {
					result, err := h.fn(ctx, input)
					ch <- hookReturn[hookResult]{hookResult{result, err}, returnedLate(ctx)}
				}(payload)

				if beforeHookResult != nil {
					beforeHookResult(ctx, ch)
				}
				res, ok := awaitHook(ctx, cancel, ch)
				if !ok {
					current[j] = preItem
					r.addWarning(fmt.Sprintf("hook timeout: %s item %d exceeded %dms",
						string(event), j, r.timeout))
				} else {
					if res.err != nil {
						return nil, h.failed(event, fmt.Errorf("%s item %d: %w", string(event), j, res.err))
					}
					if validate != nil {
						if err := validate(h.source, j, res.val); err != nil {
							return nil, h.failed(event, err)
						}
					}
					if contexts[j].has {
						injectChainContext(res.val, &contexts[j])
					}
					current[j] = res.val
				}
				if onProgress != nil {
					onProgress(j+1, len(current))
				}
			}
		}
	}
	return current, nil
}

// chainContext holds read-only page context fields extracted from the
// original typed payload for carry-forward through hook chains (issue #1216).
type chainContext struct {
	pageURL  string
	pagePath string
	fm       map[string]interface{}
	has      bool
}

// extractChainContext extracts read-only context fields from a typed hook
// payload. Returns a zero chainContext (has=false) when hookCount < 2 or
// the payload is not a recognized page type.
func extractChainContext(payload interface{}, hookCount int) chainContext {
	if hookCount < 2 {
		return chainContext{}
	}
	var pageURL, pagePath string
	var fm map[string]interface{}
	switch v := payload.(type) {
	case HookRenderedPayload:
		pageURL, pagePath, fm = v.URL, v.Path, v.FrontMatter
	case HookTransformPayload:
		pageURL, pagePath, fm = v.URL, v.Path, v.FrontMatter
	case HookFormatRenderedPayload:
		pageURL, pagePath, fm = v.URL, v.Path, v.FrontMatter
	default:
		return chainContext{}
	}
	if pageURL == "" && pagePath == "" && fm == nil {
		return chainContext{}
	}
	return chainContext{pageURL: pageURL, pagePath: pagePath, fm: fm, has: true}
}

// injectChainContext mutates a hook result in place, setting read-only
// context fields (url, path, frontMatter) so the next hook in the chain can
// access page context (issue #1216). The original payload's values always
// win — hooks cannot mutate context fields.
// Handles both map[string]interface{} (QuickJS fast path) and *ordered.Map
// (WASM/Node runtimes) result types (issue #1219).
func injectChainContext(result interface{}, cc *chainContext) {
	switch m := result.(type) {
	case map[string]interface{}:
		if cc.pageURL != "" {
			m["url"] = cc.pageURL
		}
		if cc.pagePath != "" {
			m["path"] = cc.pagePath
		}
		if cc.fm != nil {
			m["frontMatter"] = cc.fm
		}
	case *ordered.Map:
		if cc.pageURL != "" {
			m.Set("url", cc.pageURL)
		}
		if cc.pagePath != "" {
			m.Set("path", cc.pagePath)
		}
		if cc.fm != nil {
			m.Set("frontMatter", cc.fm)
		}
	}
}
