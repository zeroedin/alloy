package plugin

import (
	"context"
	"errors"
	"sync"
)

// errPluginStopped is the error plugin code returns once
// StopInProcessPlugins has stopped it.
var errPluginStopped = errors.New("plugin stopped: alloy is exiting")

// A plugin that runs inside alloy, a JS plugin on QuickJS or a .wasm
// plugin, has no process to stop. Its code runs as compiled WebAssembly,
// which Go can't interrupt, so a load that loops forever holds whatever
// waits on it. alloy dev makes these runtimes stoppable, so Ctrl-C can end
// such a load (issue #1474).
var inProcessStop = struct {
	sync.Mutex
	enabled bool
	ctx     context.Context
	cancel  context.CancelFunc
}{ctx: context.Background(), cancel: func() {}}

// EnableStoppablePlugins makes every QuickJS and WASM runtime created from
// now on stop running plugin code when StopInProcessPlugins is called.
// Stoppable runtimes check for the stop as they run, which makes plugin
// code slower, so only alloy dev calls it, before it loads any plugin.
func EnableStoppablePlugins() {
	inProcessStop.Lock()
	defer inProcessStop.Unlock()
	if inProcessStop.enabled {
		return
	}
	inProcessStop.enabled = true
	inProcessStop.ctx, inProcessStop.cancel = context.WithCancel(context.Background())
}

// StopInProcessPlugins stops plugin code running in every stoppable
// runtime. wazero applies the stop in the background, so a call in progress
// returns an error soon after, not at once, and a short call made right
// after it can still finish normally. alloy dev calls it at exit when a
// plugin load never finishes (issue #1474).
func StopInProcessPlugins() {
	inProcessStop.Lock()
	defer inProcessStop.Unlock()
	inProcessStop.cancel()
}

// stopContext returns the context in-process runtimes run plugin code
// with, and whether runtimes are stoppable.
func stopContext() (context.Context, bool) {
	inProcessStop.Lock()
	defer inProcessStop.Unlock()
	return inProcessStop.ctx, inProcessStop.enabled
}

// stoppedCall reports whether the stop ended the call that returned err.
// wazero ends such a call with an exit error that matches context.Canceled;
// any other error stays as it is, even after the stop (issue #1474).
func stoppedCall(ctx context.Context, err error) bool {
	return ctx.Err() != nil && errors.Is(err, context.Canceled)
}

// recoverStopped turns the panic qjs raises when a call into a stopped
// runtime fails into an error in *err. That panic wraps wazero's exit
// error for a canceled context. Any other panic goes on, even after the
// stop.
func recoverStopped(err *error) {
	p := recover()
	if p == nil {
		return
	}
	if e, ok := p.(error); ok && errors.Is(e, context.Canceled) {
		if ctx, _ := stopContext(); ctx.Err() != nil {
			*err = errPluginStopped
			return
		}
	}
	panic(p)
}
