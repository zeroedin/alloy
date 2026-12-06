package plugin_test

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/plugin"
)

// ── A .wasm file that fails to load closes what it opened (issue #1468) ──
// A runtime with a cache directory opens its own compilation cache before it
// loads the module, and Close closes it. When LoadModule fails, it must close
// that cache too, whatever the reason: the file isn't WebAssembly, it has no
// alloc export (not a plugin, so the registry only warns), or it fails to
// instantiate. Otherwise every failed load leaves a cache open, and alloy dev
// retries a broken plugin each time it's saved.
//
// See PLAN.md → "Error Handling" → "A plugin that fails to load fails the
// build (issue #1468)".
var _ = Describe("A .wasm file that fails to load (issue #1468)", func() {
	for _, c := range []struct {
		name, bytes, reason string
	}{
		// A valid module with no exports.
		{"has no alloc export", "\x00asm\x01\x00\x00\x00", "alloc"},
		{"isn't WebAssembly", "not wasm", "invalid WASM module"},
		// Exports memory and alloc(i32) -> i32; its start function traps.
		{"fails to instantiate", "\x00asm\x01\x00\x00\x00" +
			"\x01\x09\x02\x60\x01\x7f\x01\x7f\x60\x00\x00" +
			"\x03\x03\x02\x00\x01" +
			"\x05\x03\x01\x00\x01" +
			"\x07\x12\x02\x06memory\x02\x00\x05alloc\x00\x00" +
			"\x08\x01\x01" +
			"\x0a\x0a\x02\x04\x00\x41\x00\x0b\x03\x00\x00\x0b", "unreachable"},
	} {
		c := c
		It("closes the runtime's private compilation cache when it "+c.name, func() {
			dir := GinkgoT().TempDir()
			path := filepath.Join(dir, "lib.wasm")
			Expect(os.WriteFile(path, []byte(c.bytes), 0o644)).To(Succeed())

			rt := plugin.NewWASMRuntime()
			rt.SetCacheDir(filepath.Join(dir, "cache"))
			DeferCleanup(rt.Close)
			Expect(rt.LoadModule(path)).To(MatchError(ContainSubstring(c.reason)))
			Expect(rt.HoldsCompilationCache()).To(BeFalse(),
				"LoadModule opened a compilation cache for this module and must close it when the load fails")
		})
	}
})
