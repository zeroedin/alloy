package plugin

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/zeroedin/alloy/internal/ordered"
)

const stdoutPollutionErrFmt = "plugin bridge protocol error: expected Content-Length header, got %q — a plugin or one of its dependencies wrote non-protocol output to stdout"

func truncateSnippet(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	// Truncate at a rune boundary to avoid splitting multi-byte UTF-8.
	truncated := s[:maxLen]
	for !utf8.ValidString(truncated) && len(truncated) > 0 {
		truncated = truncated[:len(truncated)-1]
	}
	return truncated + "..."
}

//go:embed bridge.js
var bridgeScript string

// BridgeState represents the lifecycle state of the Node subprocess bridge.
type BridgeState int

const (
	// BridgeNotStarted is the initial state before Start() is called.
	BridgeNotStarted BridgeState = iota + 1
	// BridgeRunning means the Node subprocess is active and accepting messages.
	BridgeRunning
	// BridgeStopped means the Node subprocess has been shut down.
	BridgeStopped
)

// SSRInstance represents a single component instance for SSR rendering.
type SSRInstance struct {
	Hash string `json:"hash"`
	HTML string `json:"html"`
}

// Message represents a JSON-RPC message exchanged between Alloy (Go) and the
// Node bridge subprocess. Framed with LSP-style Content-Length headers over
// stdin/stdout.
type Message struct {
	ID        int           `json:"id"`
	Type      string        `json:"type,omitempty"`      // "hook", "ssr", "filter"
	Name      string        `json:"name,omitempty"`      // hook/filter name
	Payload   interface{}   `json:"payload,omitempty"`   // hook/filter payload
	Result    interface{}   `json:"result,omitempty"`    // response result
	Error     string        `json:"error,omitempty"`     // error message from bridge
	Instances []SSRInstance `json:"instances,omitempty"` // SSR render instances

	// orderedResult asks Send to decode the reply's result in key order:
	// an object becomes an *ordered.Map, at every level (issue #1374). Set
	// on the calls whose result reaches templates as data: hooks, sources
	// and filters. Other replies, such as the one to loading a plugin, are
	// read as plain maps.
	orderedResult bool
}

// orderedReply is a reply whose result is kept as sent, to be decoded in
// key order. Its Result hides the embedded Message's.
type orderedReply struct {
	Message
	Result json.RawMessage `json:"result,omitempty"`
}

// splitBodyField extracts the field name and value to send as raw bytes
// outside the JSON envelope for hook-type messages. Returns empty strings
// when split-body framing should not be used (non-hook messages, empty fields).
func splitBodyField(msg *Message) (fieldName string, fieldValue string) {
	if msg.Type != "hook" {
		return "", ""
	}

	switch p := msg.Payload.(type) {
	case HookRenderedPayload:
		if p.HTML != "" {
			return "html", p.HTML
		}
	case HookFormatRenderedPayload:
		if p.Content != "" {
			return "content", p.Content
		}
	case HookTransformPayload:
		if p.HTML != "" {
			return "html", p.HTML
		}
	case map[string]interface{}:
		if html, ok := p["html"].(string); ok && html != "" {
			return "html", html
		}
		if content, ok := p["content"].(string); ok && content != "" {
			return "content", content
		}
	}
	return "", ""
}

// EncodeMessage serializes a Message into an LSP-style framed byte sequence.
// For hook messages with large HTML/content fields, uses split-body framing:
// Content-Length: <N>\r\nX-Body-Length: <M>\r\nX-Body-Field: <field>\r\n\r\n<JSON><raw bytes>
// For all other messages, uses standard single-header framing:
// Content-Length: <N>\r\n\r\n<JSON body>
func EncodeMessage(msg *Message) ([]byte, error) {
	fieldName, fieldValue := splitBodyField(msg)
	if fieldName == "" {
		body, err := jsonCodec.Marshal(msg)
		if err != nil {
			return nil, fmt.Errorf("message encoding error: %w", err)
		}
		frame := fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
		return []byte(frame), nil
	}

	// Split-body: strip the large field from the payload before JSON encoding.
	// Work on a shallow copy to avoid mutating the caller's data.
	stripped := stripField(msg, fieldName)

	body, err := jsonCodec.Marshal(stripped)
	if err != nil {
		return nil, fmt.Errorf("message encoding error: %w", err)
	}

	rawByteLen := len(fieldValue)
	header := fmt.Sprintf("Content-Length: %d\r\nX-Body-Length: %d\r\nX-Body-Field: %s\r\n\r\n",
		len(body), rawByteLen, fieldName)

	frame := make([]byte, 0, len(header)+len(body)+rawByteLen)
	frame = append(frame, header...)
	frame = append(frame, body...)
	frame = append(frame, fieldValue...)
	return frame, nil
}

// stripField returns a shallow copy of the message with the named field
// removed from the payload. Does not mutate the original message.
// Known payload types use direct map construction (avoids marshaling the
// large field). Unknown types fall back to JSON round-trip so new payload
// structs are automatically supported without manual maintenance.
func stripField(msg *Message, fieldName string) *Message {
	cp := *msg
	switch p := msg.Payload.(type) {
	case HookRenderedPayload:
		cp.Payload = map[string]interface{}{
			"frontMatter": p.FrontMatter,
			"url":         p.URL,
			"path":        p.Path,
		}
	case HookFormatRenderedPayload:
		cp.Payload = map[string]interface{}{
			"format":      p.Format,
			"url":         p.URL,
			"path":        p.Path,
			"frontMatter": p.FrontMatter,
		}
	case HookTransformPayload:
		m := map[string]interface{}{
			"frontMatter": p.FrontMatter,
			"url":         p.URL,
			"path":        p.Path,
		}
		if len(p.TOC) > 0 {
			m["toc"] = p.TOC
		}
		cp.Payload = m
	case map[string]interface{}:
		m := make(map[string]interface{}, len(p))
		for k, v := range p {
			if k != fieldName {
				m[k] = v
			}
		}
		cp.Payload = m
	default:
		raw, err := jsonCodec.Marshal(p)
		if err != nil {
			log.Printf("warning: stripField: marshal failed for %T, split-body optimization skipped: %v", p, err)
			return &cp
		}
		var m map[string]interface{}
		if err := jsonCodec.Unmarshal(raw, &m); err != nil {
			log.Printf("warning: stripField: unmarshal failed for %T, split-body optimization skipped: %v", p, err)
			return &cp
		}
		delete(m, fieldName)
		cp.Payload = m
	}
	return &cp
}

// DecodeMessage parses an LSP-style framed byte sequence back into a Message.
// Supports both single-header and split-body (multi-header) frames.
// Returns an error if the Content-Length header is missing or malformed.
func DecodeMessage(data []byte) (*Message, error) {
	raw := string(data)

	if !strings.HasPrefix(raw, "Content-Length: ") {
		return nil, fmt.Errorf(stdoutPollutionErrFmt, truncateSnippet(raw, 80))
	}

	sepIdx := strings.Index(raw, "\r\n\r\n")
	if sepIdx < 0 {
		return nil, fmt.Errorf("malformed frame: missing header/body separator")
	}

	headers := parseFrameHeaders(raw[:sepIdx])
	afterSep := data[sepIdx+4:]

	contentLen, err := strconv.Atoi(headers["Content-Length"])
	if err != nil {
		return nil, fmt.Errorf("invalid Content-Length: %s", headers["Content-Length"])
	}
	if contentLen < 0 || contentLen > len(afterSep) {
		return nil, fmt.Errorf("invalid Content-Length: %d (available bytes: %d)", contentLen, len(afterSep))
	}

	jsonBody := afterSep[:contentLen]

	var msg Message
	if err := jsonCodec.Unmarshal(jsonBody, &msg); err != nil {
		return nil, fmt.Errorf("message decode error: %w", err)
	}

	// Inject split-body raw bytes if present
	if bodyLenStr, ok := headers["X-Body-Length"]; ok {
		bodyLen, err := strconv.Atoi(bodyLenStr)
		if err != nil {
			return nil, fmt.Errorf("invalid X-Body-Length: %s", bodyLenStr)
		}
		bodyField := headers["X-Body-Field"]
		if bodyField == "" {
			return nil, fmt.Errorf("split-body frame has X-Body-Length but missing X-Body-Field")
		}
		if bodyLen < 0 || contentLen+bodyLen > len(afterSep) {
			return nil, fmt.Errorf("invalid X-Body-Length: %d (available bytes after JSON: %d)", bodyLen, len(afterSep)-contentLen)
		}
		rawBody := string(afterSep[contentLen : contentLen+bodyLen])

		// Prefer Result map; fall back to Payload map when Result is nil
		if resultMap, ok := msg.Result.(map[string]interface{}); ok {
			resultMap[bodyField] = rawBody
		} else if msg.Result == nil {
			if payloadMap, ok := msg.Payload.(map[string]interface{}); ok {
				payloadMap[bodyField] = rawBody
			} else {
				msg.Result = map[string]interface{}{bodyField: rawBody}
			}
		} else {
			msg.Result = map[string]interface{}{bodyField: rawBody}
		}
	}

	return &msg, nil
}

// parseFrameHeaders parses the header block (before \r\n\r\n) into a map.
func parseFrameHeaders(headerBlock string) map[string]string {
	headers := make(map[string]string)
	for _, line := range strings.Split(headerBlock, "\r\n") {
		if kv := strings.SplitN(line, ": ", 2); len(kv) == 2 {
			headers[kv[0]] = kv[1]
		}
	}
	return headers
}

// NodeRuntime runs Tier 3 Node plugins via a persistent subprocess.
// Communicates via JSON-RPC over stdin/stdout using the embedded bridge.js.
type NodeRuntime struct {
	bridge         *NodeBridge
	projectRoot    string
	filters        []string
	shortcodes     []string
	hooks          []string
	sources        []string
	hookScopes     map[string]*HookScope // hook name → scope from bridge
	hookPriorities map[string]int        // hook name → priority from bridge
	pluginPaths    []string              // paths loaded via EvalFile, for worker replication
	workerPool     []*NodeBridge         // additional bridges for parallel hook dispatch
	evalWarnings   []string              // warnings from bridge eval (e.g., duplicate hooks)
	sourceTimeout  time.Duration         // timeout for source handler calls (default 5s)

	// dataMu guards siteData and workerPool. The worker pool starts in a
	// goroutine while the site loads, so SetSiteData and PrepareWorkerPool
	// can run at the same time; each holds dataMu while it sends, so no
	// process ends up with older data (issue #1509).
	dataMu   sync.Mutex
	siteData json.RawMessage // the site data as JSON, as SetSiteData was last given it
}

// NewNodeRuntime creates a new Node.js plugin runtime with its own bridge.
// Defaults to the current working directory as the project root for module resolution.
func NewNodeRuntime() *NodeRuntime {
	cwd, _ := os.Getwd()
	return &NodeRuntime{projectRoot: cwd, sourceTimeout: 5 * time.Second}
}

// ProjectRoot returns the project root used for Node module resolution.
func (r *NodeRuntime) ProjectRoot() string {
	return r.projectRoot
}

// SetProjectRoot sets the project root used for Node module resolution.
func (r *NodeRuntime) SetProjectRoot(root string) {
	r.projectRoot = root
}

// EvalFile loads a JS plugin file in the Node subprocess via ESM import().
// The absolute file path is sent to the bridge, which uses dynamic import()
// to load the plugin as a native ES module.
func (r *NodeRuntime) EvalFile(path string) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s: not a regular file", filepath.Base(path))
	}

	// Start bridge if not running
	if r.bridge == nil {
		r.bridge = NewNodeBridge(r.projectRoot)
		if err := r.bridge.Start(); err != nil {
			return fmt.Errorf("starting Node bridge: %w", err)
		}
	}

	resp, err := r.bridge.Send(&Message{
		Type:    "eval",
		Payload: absPath,
	})
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	// The bridge import()s the file and checks its default export, so Node
	// decides whether the file is a plugin (issue #1468).
	if resultMap, ok := resp.Result.(map[string]interface{}); ok && resultMap["noDefaultExport"] == true {
		return fmt.Errorf("%s: %w", filepath.Base(path), errNoDefaultExport)
	}

	r.pluginPaths = append(r.pluginPaths, absPath)

	// Parse discovered registrations from response
	if resultMap, ok := resp.Result.(map[string]interface{}); ok {
		r.addRegistrations(resultMap)
	}

	return nil
}

// addRegistrations adds the filters, shortcodes, hooks, hook scopes, sources
// and warnings a bridge response lists.
func (r *NodeRuntime) addRegistrations(resultMap map[string]interface{}) {
	if f, ok := resultMap["filters"].([]interface{}); ok {
		for _, v := range f {
			if s, ok := v.(string); ok {
				r.filters = append(r.filters, s)
			}
		}
	}
	if s, ok := resultMap["shortcodes"].([]interface{}); ok {
		for _, v := range s {
			if str, ok := v.(string); ok {
				r.shortcodes = append(r.shortcodes, str)
			}
		}
	}
	if h, ok := resultMap["hooks"].([]interface{}); ok {
		for _, v := range h {
			if s, ok := v.(string); ok {
				r.hooks = append(r.hooks, s)
			}
		}
	}
	if hs, ok := resultMap["hookScopes"].(map[string]interface{}); ok {
		if r.hookScopes == nil {
			r.hookScopes = make(map[string]*HookScope)
			r.hookPriorities = make(map[string]int)
		}
		for name, scopeVal := range hs {
			scopeMap, ok := scopeVal.(map[string]interface{})
			if !ok {
				continue
			}
			if p, ok := scopeMap["priority"].(float64); ok {
				r.hookPriorities[name] = int(p)
			}
			scope, err := parseScopeMap(scopeMap)
			if err != nil {
				log.Printf("warning: plugin hook %s: invalid scope map, using default scope: %v", name, err)
				r.hookScopes[name] = &HookScope{Pages: PagesScope{Mode: PagesScopeAll}}
				continue
			}
			r.hookScopes[name] = scope
		}
	}
	if sr, ok := resultMap["sources"].([]interface{}); ok {
		for _, v := range sr {
			if s, ok := v.(string); ok {
				r.sources = append(r.sources, s)
			}
		}
	}
	if ws, ok := resultMap["warnings"].([]interface{}); ok {
		for _, w := range ws {
			if s, ok := w.(string); ok {
				r.evalWarnings = append(r.evalWarnings, s)
			}
		}
	}
}

// RefreshRegistrations asks the bridge for everything the plugin has
// registered so far, and replaces the names this runtime reports with it.
// The plugin's onDevServerStart hook runs after its load and can register
// more (issue #1474).
func (r *NodeRuntime) RefreshRegistrations() error {
	if r.bridge == nil {
		return nil
	}
	resp, err := r.bridge.Send(&Message{Type: "registrations"})
	if err != nil {
		return err
	}
	resultMap, ok := resp.Result.(map[string]interface{})
	if !ok {
		return fmt.Errorf("unexpected registrations response: %T", resp.Result)
	}
	r.filters, r.shortcodes, r.hooks, r.sources = nil, nil, nil, nil
	r.addRegistrations(resultMap)
	return nil
}

// RegisteredFilters returns the names of filters registered by the Node plugin.
func (r *NodeRuntime) RegisteredFilters() []string {
	return r.filters
}

// CallFilter routes a filter call through the Node subprocess.
func (r *NodeRuntime) CallFilter(name string, input interface{}, args ...interface{}) (interface{}, error) {
	if r.bridge == nil {
		return input, nil
	}
	payload := map[string]interface{}{
		"input": input,
		"args":  args,
	}
	resp, err := r.bridge.Send(&Message{
		Type:          "filter",
		Name:          name,
		Payload:       payload,
		orderedResult: true,
	})
	if err != nil {
		return nil, fmt.Errorf("node filter %q: %w", name, err)
	}
	// The result's own keys win over size and first, as for any plugin
	// filter's result (issue #1366).
	return ordered.OwnKeysFirst(resp.Result), nil
}

// RegisteredShortcodes returns the names of shortcodes registered by the Node plugin.
func (r *NodeRuntime) RegisteredShortcodes() []string {
	return r.shortcodes
}

// CallShortcode routes a shortcode call through the Node subprocess.
func (r *NodeRuntime) CallShortcode(name string, args []string, innerContent string) (string, error) {
	if r.bridge == nil {
		return innerContent, nil
	}
	resp, err := r.bridge.Send(&Message{
		Type: "shortcode",
		Name: name,
		Payload: map[string]interface{}{
			"args":    args,
			"content": innerContent,
		},
	})
	if err != nil {
		return "", fmt.Errorf("node shortcode %q: %w", name, err)
	}
	if result, ok := resp.Result.(string); ok {
		return result, nil
	}
	return fmt.Sprint(resp.Result), nil
}

// RegisteredHooks returns the deduplicated names of hooks registered by the Node plugin.
func (r *NodeRuntime) RegisteredHooks() []string {
	seen := make(map[string]bool, len(r.hooks))
	deduped := make([]string, 0, len(r.hooks))
	for _, name := range r.hooks {
		if !seen[name] {
			seen[name] = true
			deduped = append(deduped, name)
		}
	}
	return deduped
}

// RegisteredHookDetails returns hook registrations with priority and scope.
func (r *NodeRuntime) RegisteredHookDetails() []HookRegistration {
	regs := make([]HookRegistration, 0, len(r.hooks))
	seen := make(map[string]bool, len(r.hooks))
	for _, name := range r.hooks {
		if seen[name] {
			continue
		}
		seen[name] = true
		priority := 50
		if r.hookPriorities != nil {
			if p, ok := r.hookPriorities[name]; ok {
				priority = p
			}
		}
		var scope *HookScope
		if r.hookScopes != nil {
			scope = r.hookScopes[name]
		}
		regs = append(regs, HookRegistration{Name: name, Priority: priority, Scope: scope})
	}
	return regs
}

// RegisteredSources returns the names of data sources registered by the Node plugin.
func (r *NodeRuntime) RegisteredSources() []string {
	return r.sources
}

// CallSource invokes a registered data source handler in the Node subprocess.
// Applies sourceTimeout (default 5s) to prevent slow handlers from hanging the build.
func (r *NodeRuntime) CallSource(name string, config map[string]interface{}) (interface{}, error) {
	if r.bridge == nil {
		return nil, fmt.Errorf("source %q: bridge not started", name)
	}
	found := false
	for _, s := range r.sources {
		if s == name {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("source %q not registered", name)
	}

	timeout := r.sourceTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	type sendResult struct {
		resp *Message
		err  error
	}
	ch := make(chan sendResult, 1)
	go func() {
		resp, err := r.bridge.Send(&Message{
			Type:          "source",
			Name:          name,
			Payload:       config,
			orderedResult: true,
		})
		ch <- sendResult{resp, err}
	}()

	select {
	case res := <-ch:
		if res.err != nil {
			return nil, fmt.Errorf("node source %q: %w", name, res.err)
		}
		// The source's own size and first keys win, as they did when its
		// result was a plain map, and as for a filter's result.
		return ordered.OwnKeysFirst(res.resp.Result), nil
	case <-time.After(timeout):
		return nil, fmt.Errorf("node source %q: context deadline exceeded", name)
	}
}

// SetSourceTimeout configures the timeout for source handler calls.
func (r *NodeRuntime) SetSourceTimeout(d time.Duration) {
	r.sourceTimeout = d
}

// EvalWarnings returns warnings collected during EvalFile calls.
func (r *NodeRuntime) EvalWarnings() []string {
	return r.evalWarnings
}

// CallHook routes a hook call through the Node subprocess.
func (r *NodeRuntime) CallHook(name string, payload interface{}) (interface{}, error) {
	if r.bridge == nil {
		return payload, nil
	}
	resp, err := r.bridge.Send(&Message{
		Type:          "hook",
		Name:          name,
		Payload:       payload,
		orderedResult: true,
	})
	if err != nil {
		return nil, fmt.Errorf("node hook %q: %w", name, err)
	}
	return resp.Result, nil
}

// PrepareWorkerPool starts n-1 additional Node bridges for parallel hook dispatch.
// Each worker loads the same plugin files as the primary bridge.
// Skipped when the runtime has no hooks (only filters/shortcodes).
func (r *NodeRuntime) PrepareWorkerPool(n int) error {
	if n <= 1 || r.bridge == nil || len(r.pluginPaths) == 0 || len(r.hooks) == 0 {
		return nil
	}

	numWorkers := n - 1
	workers := make([]*NodeBridge, numWorkers)
	errs := make(chan error, numWorkers)

	for i := 0; i < numWorkers; i++ {
		go func(idx int) {
			b := NewNodeBridge(r.projectRoot)
			if err := b.Start(); err != nil {
				errs <- fmt.Errorf("worker %d: %w", idx, err)
				return
			}
			for _, path := range r.pluginPaths {
				if _, err := b.Send(&Message{Type: "eval", Payload: path}); err != nil {
					b.Stop()
					errs <- fmt.Errorf("worker %d eval: %w", idx, err)
					return
				}
			}
			workers[idx] = b
			errs <- nil
		}(i)
	}

	// Drain all goroutines before accessing workers slice to avoid a data race.
	var firstErr error
	for i := 0; i < numWorkers; i++ {
		if err := <-errs; err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		for _, w := range workers {
			if w != nil {
				w.Stop()
			}
		}
		return fmt.Errorf("worker pool: %w", firstErr)
	}
	r.dataMu.Lock()
	defer r.dataMu.Unlock()
	for _, w := range workers {
		if err := sendSiteData(w, r.siteData); err != nil {
			for _, w := range workers {
				w.Stop()
			}
			return fmt.Errorf("worker pool: %w", err)
		}
	}
	r.workerPool = workers
	return nil
}

// CloseWorkers shuts down all worker pool bridges.
func (r *NodeRuntime) CloseWorkers() {
	r.dataMu.Lock()
	defer r.dataMu.Unlock()
	for _, w := range r.workerPool {
		if w != nil {
			w.Stop()
		}
	}
	r.workerPool = nil
}

// BatchCallHook distributes payloads across the worker pool for parallel processing.
// Uses per-page IPC dispatch which outperforms large batch JSON serialization.
func (r *NodeRuntime) BatchCallHook(name string, payloads []interface{}, onProgress func(int)) ([]interface{}, error) {
	if r.bridge == nil {
		return payloads, nil
	}

	bridges := []*NodeBridge{r.bridge}
	r.dataMu.Lock()
	for _, w := range r.workerPool {
		if w != nil {
			bridges = append(bridges, w)
		}
	}
	r.dataMu.Unlock()
	numBridges := len(bridges)

	results := make([]interface{}, len(payloads))
	var completed atomic.Int64
	var firstErr error
	var errOnce sync.Once
	var wg sync.WaitGroup

	chunkSize := (len(payloads) + numBridges - 1) / numBridges
	for w := 0; w < numBridges; w++ {
		start := w * chunkSize
		if start >= len(payloads) {
			break
		}
		end := start + chunkSize
		if end > len(payloads) {
			end = len(payloads)
		}
		wg.Add(1)
		go func(bridge *NodeBridge, lo, hi int) {
			defer wg.Done()
			for i := lo; i < hi; i++ {
				resp, err := bridge.Send(&Message{
					Type:          "hook",
					Name:          name,
					Payload:       payloads[i],
					orderedResult: true,
				})
				if err != nil {
					errOnce.Do(func() {
						firstErr = fmt.Errorf("item %d (chunk %d-%d): %w", i, lo, hi-1, err)
					})
					return
				}
				results[i] = resp.Result
				if onProgress != nil {
					onProgress(int(completed.Add(1)))
				}
			}
		}(bridges[w], start, end)
	}
	wg.Wait()

	if firstErr != nil {
		return nil, fmt.Errorf("node batch hook %q: %w", name, firstErr)
	}
	return results, nil
}

// SetSiteData gives the plugin the site data as alloy.data, frozen at every
// level, in every Node process it runs in: the primary bridge and each
// worker. It marshals the data once and keeps the JSON, which
// PrepareWorkerPool and Restart send to the processes they start
// (issue #1509).
//
// It sends to every process even after one fails, and stops a worker
// whose send failed and drops it from the pool, so no worker renders with
// older data. It returns every error.
func (r *NodeRuntime) SetSiteData(data map[string]interface{}) error {
	if data == nil {
		data = make(map[string]interface{})
	}
	jsonBytes, err := jsonCodec.Marshal(data)
	if err != nil {
		return fmt.Errorf("serializing site data: %w", err)
	}
	r.dataMu.Lock()
	defer r.dataMu.Unlock()
	r.siteData = jsonBytes
	var errs []error
	if err := sendSiteData(r.bridge, r.siteData); err != nil {
		errs = append(errs, err)
	}
	kept := make([]*NodeBridge, 0, len(r.workerPool))
	for _, w := range r.workerPool {
		if w == nil {
			continue
		}
		if err := sendSiteData(w, r.siteData); err != nil {
			w.Stop()
			errs = append(errs, fmt.Errorf("worker stopped: %w", err))
			continue
		}
		kept = append(kept, w)
	}
	r.workerPool = kept
	return errors.Join(errs...)
}

// sendSiteData sends data to one Node process as its alloy.data. A nil
// bridge, or no data yet, sends nothing.
func sendSiteData(b *NodeBridge, data json.RawMessage) error {
	if b == nil || data == nil {
		return nil
	}
	if _, err := b.Send(&Message{Type: "setData", Payload: data}); err != nil {
		return fmt.Errorf("sending site data to Node: %w", err)
	}
	return nil
}

// Restart stops the Node bridge subprocess and worker pool, then starts
// a fresh bridge and re-evaluates all previously loaded plugin files.
// Used when onFileChanged returns restart: true — Node's ESM module cache
// holds stale references, so a fresh process is needed to re-import
// changed component definitions (issue #1100).
//
// Restart re-sends eval messages but does not parse the responses to
// refresh filter/hook/shortcode registrations. This is safe because
// restart is for clearing ESM caches when imported dependencies change,
// not when the plugin's own registrations change. If plugin registrations
// change, a full rebuild (which creates fresh runtimes) is required.
//
// Worker pools are not recreated — the dev server registry never has
// worker pools (PrepareWorkerPool is only called inside pipeline.Build
// on a separate registry). If future refactoring moves worker pool
// setup to the dev registry, this method would need updating.
func (r *NodeRuntime) Restart() error {
	r.CloseWorkers()
	if r.bridge != nil {
		r.bridge.Stop()
		r.bridge = nil
	}

	if len(r.pluginPaths) == 0 {
		return nil
	}

	bridge := NewNodeBridge(r.projectRoot)
	if err := bridge.Start(); err != nil {
		bridge.Stop()
		return fmt.Errorf("restarting Node bridge: %w", err)
	}
	r.bridge = bridge
	for _, path := range r.pluginPaths {
		if _, err := r.bridge.Send(&Message{Type: "eval", Payload: path}); err != nil {
			r.bridge.Stop()
			r.bridge = nil
			return fmt.Errorf("restarting Node bridge: re-eval %s: %w", filepath.Base(path), err)
		}
	}
	// The new process gets the site data the old one had (issue #1509).
	r.dataMu.Lock()
	defer r.dataMu.Unlock()
	if err := sendSiteData(r.bridge, r.siteData); err != nil {
		r.bridge.Stop()
		r.bridge = nil
		return fmt.Errorf("restarting Node bridge: %w", err)
	}
	return nil
}

// Close shuts down the worker pool and primary Node subprocess.
func (r *NodeRuntime) Close() {
	r.CloseWorkers()
	if r.bridge != nil {
		r.bridge.Stop()
	}
}

// NodeBridge manages the lifecycle of the Node subprocess used for Tier 3 plugins.
// Communication uses length-prefixed JSON-RPC over stdin/stdout.
type NodeBridge struct {
	state       BridgeState
	projectRoot string
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	stdout      *bufio.Reader
	mu          sync.Mutex
	nextID      int
	scriptPath  string

	// stopMu serializes Stop, which StopAllNodeBridges can call from
	// another goroutine while a request holds mu (issue #1474).
	stopMu sync.Mutex
}

// liveBridges holds every running Node bridge, so StopAllNodeBridges can
// stop one whose request never returns (issue #1474).
var liveBridges = struct {
	sync.Mutex
	set map[*NodeBridge]struct{}
}{set: map[*NodeBridge]struct{}{}}

// StopAllNodeBridges kills every running Node bridge, in parallel, without
// waiting for its process to exit on its own. A request in progress on one
// of them returns an error. alloy dev calls it at exit when a plugin load
// never finishes (issue #1474).
func StopAllNodeBridges() {
	liveBridges.Lock()
	bridges := make([]*NodeBridge, 0, len(liveBridges.set))
	for b := range liveBridges.set {
		bridges = append(bridges, b)
	}
	liveBridges.Unlock()
	var wg sync.WaitGroup
	for _, b := range bridges {
		wg.Add(1)
		go func(b *NodeBridge) {
			defer wg.Done()
			b.stop(0)
		}(b)
	}
	wg.Wait()
}

func pidFilePath(projectRoot string) string {
	return filepath.Join(projectRoot, ".alloy", "workers.pid")
}

var (
	stalePIDCleanupMu    sync.Mutex
	stalePIDCleanupRoots = make(map[string]bool)
)

func cleanStalePIDsOnce(projectRoot string) {
	key := filepath.Clean(projectRoot)
	stalePIDCleanupMu.Lock()
	defer stalePIDCleanupMu.Unlock()
	if stalePIDCleanupRoots[key] {
		return
	}
	stalePIDCleanupRoots[key] = true
	cleanStalePIDs(projectRoot)
}

// NewNodeBridge creates a Node bridge for the given project root.
func NewNodeBridge(projectRoot string) *NodeBridge {
	return &NodeBridge{
		state:       BridgeNotStarted,
		projectRoot: projectRoot,
	}
}

// State returns the current lifecycle state of the bridge.
func (b *NodeBridge) State() BridgeState {
	return b.state
}

// WorkingDir returns the working directory of the Node subprocess.
func (b *NodeBridge) WorkingDir() string {
	if b.cmd != nil && b.cmd.Dir != "" {
		return b.cmd.Dir
	}
	return b.projectRoot
}

// PID returns the process ID of the Node subprocess, or 0 if not running.
func (b *NodeBridge) PID() int {
	if b.cmd != nil && b.cmd.Process != nil {
		return b.cmd.Process.Pid
	}
	return 0
}

// Start spawns the Node subprocess with the embedded bridge script.
// When a project root is available, the bridge script is written under
// .alloy/ so Node's module resolution can find node_modules/ via
// normal ancestor directory traversal.
func (b *NodeBridge) Start() error {
	scriptPath, err := b.writeBridgeScript()
	if err != nil {
		return err
	}
	b.scriptPath = scriptPath

	b.cmd = exec.Command("node", b.scriptPath)
	setProcGroup(b.cmd)
	if b.projectRoot != "" {
		if info, err := os.Stat(b.projectRoot); err == nil && info.IsDir() {
			b.cmd.Dir = b.projectRoot
		}
	}
	b.cmd.Stderr = os.Stderr

	b.stdin, err = b.cmd.StdinPipe()
	if err != nil {
		os.Remove(b.scriptPath)
		return fmt.Errorf("stdin pipe: %w", err)
	}
	stdoutPipe, err := b.cmd.StdoutPipe()
	if err != nil {
		os.Remove(b.scriptPath)
		return fmt.Errorf("stdout pipe: %w", err)
	}
	b.stdout = bufio.NewReader(stdoutPipe)

	cleanStalePIDsOnce(b.projectRoot)

	if err := b.cmd.Start(); err != nil {
		os.Remove(b.scriptPath)
		return fmt.Errorf("starting node: %w", err)
	}

	addPIDToFile(b.projectRoot, b.cmd.Process.Pid)

	b.state = BridgeRunning
	liveBridges.Lock()
	liveBridges.set[b] = struct{}{}
	liveBridges.Unlock()
	return nil
}

// writeBridgeScript writes the embedded bridge script to a new file of
// this bridge's own, as .mjs so Node always treats it as ESM (required
// for dynamic import()). Prefers projectRoot/.alloy/ so Node can resolve
// node_modules/ via ancestor traversal. Falls back to OS temp dir.
//
// No two bridges share a file: a worker pool starts its bridges at the
// same time, and rewriting a shared file lets another bridge's Node load
// it empty, while one bridge's Stop would delete another's script
// (issue #1450).
func (b *NodeBridge) writeBridgeScript() (string, error) {
	if b.projectRoot != "" {
		alloyDir := filepath.Join(b.projectRoot, ".alloy")
		if err := os.MkdirAll(alloyDir, 0755); err == nil {
			if path, err := writeScriptFile(alloyDir, "bridge-*.mjs"); err == nil {
				return path, nil
			}
		}
	}
	return writeScriptFile("", "alloy-bridge-*.mjs")
}

// writeScriptFile writes the bridge script to a new file in dir, named
// from pattern, and returns its path. It removes the file on failure.
func writeScriptFile(dir, pattern string) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", fmt.Errorf("creating bridge script: %w", err)
	}
	if _, err := f.WriteString(bridgeScript); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", fmt.Errorf("writing bridge script: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", fmt.Errorf("writing bridge script: %w", err)
	}
	return f.Name(), nil
}

// Send sends a JSON-RPC message and reads the response.
// Supports both single-header and multi-header (split-body) responses.
func (b *NodeBridge) Send(msg *Message) (*Message, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.nextID++
	msg.ID = b.nextID

	encoded, err := EncodeMessage(msg)
	if err != nil {
		return nil, err
	}

	if _, err := b.stdin.Write(encoded); err != nil {
		return nil, fmt.Errorf("writing to node: %w", err)
	}

	// Read response headers (multi-header loop until blank line).
	// The first line must start with "Content-Length:" — anything else
	// is stdout pollution from a plugin or its dependencies.
	headers := make(map[string]string)
	first := true
	for {
		line, readErr := b.stdout.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")

		if line == "" {
			if readErr != nil {
				return nil, fmt.Errorf("reading response header: %w", readErr)
			}
			break // blank line = end of headers
		}

		if first && !strings.HasPrefix(line, "Content-Length:") {
			return nil, fmt.Errorf(stdoutPollutionErrFmt, truncateSnippet(line, 80))
		}
		first = false

		if kv := strings.SplitN(line, ": ", 2); len(kv) == 2 {
			headers[kv[0]] = kv[1]
		} else if !strings.HasPrefix(line, "X-Body-") {
			return nil, fmt.Errorf(stdoutPollutionErrFmt, truncateSnippet(line, 80))
		}

		if readErr != nil {
			return nil, fmt.Errorf("reading response header: %w", readErr)
		}
	}

	clStr, hasContentLen := headers["Content-Length"]
	if !hasContentLen {
		return nil, fmt.Errorf("malformed response: missing Content-Length header")
	}
	contentLen, err := strconv.Atoi(clStr)
	if err != nil {
		return nil, fmt.Errorf("invalid Content-Length: %s", clStr)
	}
	if contentLen < 0 {
		return nil, fmt.Errorf("invalid Content-Length: %d", contentLen)
	}

	// Read JSON body
	body := make([]byte, contentLen)
	if _, err := io.ReadFull(b.stdout, body); err != nil {
		return nil, fmt.Errorf("reading response body: %w", err)
	}

	var resp Message
	if msg.orderedResult {
		var reply orderedReply
		if err := jsonCodec.Unmarshal(body, &reply); err != nil {
			return nil, fmt.Errorf("decoding response: %w", err)
		}
		resp = reply.Message
		if len(reply.Result) > 0 {
			result, err := ordered.UnmarshalJSONValue(reply.Result)
			if err != nil {
				return nil, fmt.Errorf("decoding response result: %w", err)
			}
			resp.Result = result
		}
	} else if err := jsonCodec.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}

	// Read split-body raw bytes if present
	if bodyLenStr, ok := headers["X-Body-Length"]; ok {
		bodyLen, err := strconv.Atoi(bodyLenStr)
		if err != nil {
			return nil, fmt.Errorf("invalid X-Body-Length: %s", bodyLenStr)
		}
		bodyField := headers["X-Body-Field"]
		if bodyField == "" {
			return nil, fmt.Errorf("split-body response has X-Body-Length but missing X-Body-Field")
		}
		if bodyLen < 0 {
			return nil, fmt.Errorf("invalid X-Body-Length: %d", bodyLen)
		}
		rawBody := make([]byte, bodyLen)
		if _, err := io.ReadFull(b.stdout, rawBody); err != nil {
			return nil, fmt.Errorf("reading split body: %w", err)
		}
		switch result := resp.Result.(type) {
		case *ordered.Map:
			result.Set(bodyField, string(rawBody))
		case map[string]interface{}:
			result[bodyField] = string(rawBody)
		default:
			if msg.orderedResult {
				m := ordered.New()
				m.Set(bodyField, string(rawBody))
				resp.Result = m
			} else {
				resp.Result = map[string]interface{}{bodyField: string(rawBody)}
			}
		}
	}

	if resp.Error != "" {
		return nil, fmt.Errorf("node error: %s", resp.Error)
	}

	if resp.ID != msg.ID {
		return nil, fmt.Errorf("response ID mismatch: sent %d, got %d", msg.ID, resp.ID)
	}

	return &resp, nil
}

// Stop gracefully shuts down the Node subprocess and its process group.
func (b *NodeBridge) Stop() error {
	return b.stop(5 * time.Second)
}

// stop ends the bridge, giving the Node process up to grace to exit on its
// own before it is killed.
func (b *NodeBridge) stop(grace time.Duration) error {
	b.stopMu.Lock()
	defer b.stopMu.Unlock()
	liveBridges.Lock()
	delete(liveBridges.set, b)
	liveBridges.Unlock()
	if b.stdin != nil {
		b.stdin.Close()
	}
	if b.cmd != nil && b.cmd.Process != nil {
		pid := b.cmd.Process.Pid
		ctx, cancel := context.WithTimeout(context.Background(), grace)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- b.cmd.Wait() }()
		select {
		case <-done:
		case <-ctx.Done():
			killProcGroup(pid)
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				b.cmd.Process.Kill()
				<-done
			}
		}
		removePIDFromFile(b.projectRoot, pid)
		b.cmd = nil
	}
	if b.scriptPath != "" {
		os.Remove(b.scriptPath)
		b.scriptPath = ""
	}
	b.state = BridgeStopped
	return nil
}
