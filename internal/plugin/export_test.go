package plugin

import (
	"bufio"
	"context"
	"io"
	"path/filepath"
	"sync/atomic"
)

var ParseScopeJSON = parseScopeJSON
var ParseScopeMap = parseScopeMap

// ResetStalePIDCleanup clears the once-per-root guard so each test
// gets a fresh cleanup pass regardless of execution order.
func ResetStalePIDCleanup(projectRoot string) {
	key := filepath.Clean(projectRoot)
	stalePIDCleanupMu.Lock()
	defer stalePIDCleanupMu.Unlock()
	delete(stalePIDCleanupRoots, key)
}

// AppendHook appends a hook name to a NodeRuntime's internal hooks slice for testing.
func AppendHook(r *NodeRuntime, name string) {
	r.hooks = append(r.hooks, name)
}

// RegisterRuntime exposes Registry.registerRuntime for testing EvalWarner forwarding.
func RegisterRuntime(reg *Registry, rt PluginFilterRuntime, name string, hooks *HookRegistry) {
	reg.registerRuntime(rt, name, hooks)
}

// SetPluginPaths replaces a NodeRuntime's pluginPaths for testing restart error paths.
func SetPluginPaths(r *NodeRuntime, paths []string) {
	r.pluginPaths = paths
}

// AppendPluginPath appends a single path to a NodeRuntime's pluginPaths for testing.
func AppendPluginPath(r *NodeRuntime, path string) {
	r.pluginPaths = append(r.pluginPaths, path)
}

// HookPriorities returns the priorities of all registered hooks for a given event.
func HookPriorities(r *HookRegistry, event HookName) []int {
	hooks := r.hooks[event]
	priorities := make([]int, len(hooks))
	for i, h := range hooks {
		priorities[i] = h.priority
	}
	return priorities
}

// HasBatchHook returns true if any hook registered for the event has a batch function.
func HasBatchHook(r *HookRegistry, event HookName) bool {
	for _, h := range r.hooks[event] {
		if h.batchFn != nil {
			return true
		}
	}
	return false
}

// nopWriteCloser wraps an io.Writer to satisfy io.WriteCloser.
type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// NewBridgeWithReader creates a NodeBridge wired to the given reader
// for testing Send's error-path diagnostic without a live subprocess.
// The bridge is set to BridgeRunning state with stdin going to io.Discard.
func NewBridgeWithReader(reader *bufio.Reader) *NodeBridge {
	return &NodeBridge{
		state:  BridgeRunning,
		stdout: reader,
		stdin:  nopWriteCloser{io.Discard},
	}
}

// SetBeforeHookResult sets the seam that runs just before each wait for a
// hook's result (issue #1447). The returned func puts it back to nil.
func SetBeforeHookResult(f func(ctx context.Context, ch interface{})) func() {
	beforeHookResult = f
	return func() { beforeHookResult = nil }
}

// HoldsCompilationCache reports whether the runtime still holds the private
// compilation cache SetCacheDir made, which Close closes (issue #1468).
func (r *WASMRuntime) HoldsCompilationCache() bool {
	return r.cache != nil
}

// ResetInProcessStop puts the in-process plugin stop back to how a process
// starts: not enabled and not stopped, so one spec's stop doesn't reach the
// next (issue #1474).
func ResetInProcessStop() {
	inProcessStop.Lock()
	defer inProcessStop.Unlock()
	inProcessStop.enabled = false
	inProcessStop.ctx, inProcessStop.cancel = context.Background(), func() {}
}

// MemoryByte returns the byte at offset in the module's memory. A spec's
// looping .wasm function writes there before it loops, so the spec knows the
// call is running (issue #1474).
func (r *WASMRuntime) MemoryByte(offset uint32) byte {
	if r.mod == nil || r.mod.Memory() == nil {
		return 0
	}
	b, _ := r.mod.Memory().ReadByte(offset)
	return b
}

// replyByteCounter counts the bytes read through it.
type replyByteCounter struct {
	r io.Reader
	n atomic.Int64
}

func (c *replyByteCounter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

// CountReplyBytes makes a NodeRuntime's bridge count the bytes it reads
// from Node from now on, and returns a func that gives the count so far.
// The specs on what a hook's reply carries use it (issue #1508).
func CountReplyBytes(r *NodeRuntime) func() int64 {
	c := &replyByteCounter{r: r.bridge.stdout}
	r.bridge.stdout = bufio.NewReader(c)
	return func() int64 { return c.n.Load() }
}
