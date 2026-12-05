package plugin_test

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/plugin"
)

// ── A .wasm file that isn't a plugin closes what it opened (issue #1468) ──
// Valid WebAssembly with no alloc export isn't a plugin: LoadModule returns
// an error, and the registry only warns. A runtime with a cache directory
// opens its own compilation cache before it loads the module, and Close
// closes it. LoadModule must close it on this path too, or every such file
// leaves a cache open: in alloy dev, once per reload.
//
// See PLAN.md → "Error Handling" → "A plugin that fails to load fails the
// build (issue #1468)".
var _ = Describe("A .wasm file with no alloc export (issue #1468)", func() {
	It("closes the runtime's private compilation cache", func() {
		dir := GinkgoT().TempDir()
		path := filepath.Join(dir, "lib.wasm")
		// A valid module with no exports.
		Expect(os.WriteFile(path, []byte("\x00asm\x01\x00\x00\x00"), 0o644)).To(Succeed())

		rt := plugin.NewWASMRuntime()
		rt.SetCacheDir(filepath.Join(dir, "cache"))
		DeferCleanup(rt.Close)
		Expect(rt.LoadModule(path)).To(MatchError(ContainSubstring("alloc")))
		Expect(rt.HoldsCompilationCache()).To(BeFalse(),
			"LoadModule opened a compilation cache for this module and must close it when the module isn't a plugin")
	})
})
