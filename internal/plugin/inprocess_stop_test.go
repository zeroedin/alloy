package plugin_test

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/plugin"
)

// ── alloy dev stops in-process plugins at exit (issue #1474) ──────────────
// A JS plugin on QuickJS or a .wasm plugin runs inside alloy, so alloy dev
// stops it at exit by cancelling the runtimes it made stoppable. A call
// that the stop ends returns "plugin stopped: alloy is exiting". Only that
// stop is turned into the error: any other panic still goes through, even
// after the stop. And a load the stop ends fails, so a half-loaded plugin
// never counts as loaded.
//
// See PLAN.md → "alloy dev rebuilds with the plugins as last loaded (issue
// #1474)".
var _ = Describe("Stopping in-process plugins at alloy dev's exit (issue #1474)", func() {
	BeforeEach(func() {
		plugin.EnableStoppablePlugins()
		DeferCleanup(plugin.ResetInProcessStop)
	})

	quickJS := func(js string) *plugin.QuickJSRuntime {
		GinkgoHelper()
		path := filepath.Join(GinkgoT().TempDir(), "p.js")
		Expect(os.WriteFile(path, []byte(js), 0o644)).To(Succeed())
		rt := plugin.NewQuickJSRuntime()
		Expect(rt.Init()).To(Succeed())
		Expect(rt.EvalFile(path)).To(Succeed())
		DeferCleanup(rt.Close)
		return rt
	}

	// qjs compiles QuickJS once per process and reuses it. A runtime made
	// before EnableStoppablePlugins must not keep later runtimes from being
	// stopped: whatever ran first, a stoppable runtime's running call ends
	// when the plugins are stopped.
	It("stops a running QuickJS call even when a plain runtime was made first", func() {
		plugin.ResetInProcessStop()
		quickJS(`export default function(alloy) { alloy.filter("mark", (s) => "M-" + s); }`)

		plugin.EnableStoppablePlugins()
		// The filter prints ENTERED, then spins for 15 seconds, so a run
		// that can't stop it fails instead of hanging. QuickJS writes to the
		// os.Stdout it finds when it starts, so a pipe there carries the
		// filter's ENTERED to the spec: the stop comes only once the call is
		// running, not before it starts.
		read, write, err := os.Pipe()
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(read.Close)
		DeferCleanup(write.Close)
		stdout := os.Stdout
		os.Stdout = write
		rt := func() *plugin.QuickJSRuntime {
			defer func() { os.Stdout = stdout }()
			return quickJS(`export default function(alloy) {
  alloy.filter("spin", (s) => { console.log("ENTERED"); const end = Date.now() + 15000; while (Date.now() < end) {} return "done"; });
}`)
		}()
		entered := make(chan string, 1)
		go func() {
			line, _ := bufio.NewReader(read).ReadString('\n')
			entered <- line
		}()
		type result struct {
			out      interface{}
			err      error
			panicked interface{}
		}
		done := make(chan result, 1)
		go func() {
			var res result
			defer func() {
				res.panicked = recover()
				done <- res
			}()
			res.out, res.err = rt.CallFilter("spin", "x")
		}()
		Eventually(entered, 5*time.Second).Should(Receive(Equal("ENTERED\n")), "sanity: the call is running")

		plugin.StopInProcessPlugins()
		var res result
		Eventually(done, 5*time.Second).Should(Receive(&res),
			"the stop must end the running call, even though a plain runtime compiled QuickJS first")
		Expect(res.panicked).To(BeNil(), "a call the stop ends must not panic")
		Expect(res.err).To(MatchError(ContainSubstring("plugin stopped: alloy is exiting")))
	})

	// The hook call is what the stop ends. A panic in BatchCallHook's
	// onProgress callback is the caller's own, so it goes through as it is,
	// even after the stop and even when it wraps context.Canceled.
	for _, c := range []struct {
		name  string
		value interface{}
	}{
		{"a plain panic", "progress broke"},
		{"a panic that wraps context.Canceled", fmt.Errorf("progress broke: %w", context.Canceled)},
	} {
		c := c
		It("lets "+c.name+" from BatchCallHook's onProgress through after the stop", func() {
			rt := quickJS(`export default function(alloy) {
  alloy.hook("onPageRendered", {}, (page) => ({ html: page.html }));
}`)
			payloads := []interface{}{
				plugin.HookRenderedPayload{HTML: "<p>a</p>", FrontMatter: map[string]interface{}{}, URL: "/a/", Path: "content/a.md"},
				plugin.HookRenderedPayload{HTML: "<p>b</p>", FrontMatter: map[string]interface{}{}, URL: "/b/", Path: "content/b.md"},
			}
			onProgress := func(int) {
				plugin.StopInProcessPlugins()
				panic(c.value)
			}
			Expect(func() { _, _ = rt.BatchCallHook("onPageRendered", payloads, onProgress) }).
				To(PanicWith(c.value), "a panic from onProgress is not the plugin's stop")
		})
	}

	// hooks() returns (0, 0), so the load asks last_error() why, and
	// last_error() loops forever. A stop there leaves no message, but the
	// load didn't finish, so it fails. The module has no imports, so it
	// can't tell the spec it reached last_error(); the error naming hooks()
	// shows the stop came during that check, not at an earlier stage.
	It("fails a .wasm load that the stop ends while it checks hooks()", func() {
		wasm := "\x00asm\x01\x00\x00\x00" +
			// types: (i32) -> i32, () -> i64
			"\x01\x0a\x02\x60\x01\x7f\x01\x7f\x60\x00\x01\x7e" +
			// funcs: alloc, hooks, last_error
			"\x03\x04\x03\x00\x01\x01" +
			"\x05\x03\x01\x00\x01" +
			"\x07\x27\x04\x06memory\x02\x00\x05alloc\x00\x00\x05hooks\x00\x01\x0alast_error\x00\x02" +
			// alloc returns 0; hooks returns 0; last_error loops forever
			"\x0a\x15\x03\x04\x00\x41\x00\x0b\x04\x00\x42\x00\x0b\x09\x00\x03\x40\x0c\x00\x0b\x42\x00\x0b"
		path := filepath.Join(GinkgoT().TempDir(), "lib.wasm")
		Expect(os.WriteFile(path, []byte(wasm), 0o644)).To(Succeed())

		rt := plugin.NewWASMRuntime()
		DeferCleanup(rt.Close)
		done := make(chan error, 1)
		go func() { done <- rt.LoadModule(path) }()
		Consistently(done, 500*time.Millisecond).ShouldNot(Receive(),
			"sanity: the load is stuck in last_error()")

		plugin.StopInProcessPlugins()
		var err error
		Eventually(done, 5*time.Second).Should(Receive(&err), "the stop ends the load")
		Expect(err).To(MatchError(ContainSubstring("hooks()")),
			"a load the stop ended during its hooks() check must fail, not count as loaded")
	})
})
