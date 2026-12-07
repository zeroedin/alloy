package plugin_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/plugin"
)

// ── What a JS plugin's onFileChanged returns is honored (issue #1500) ───────
// alloy dev reads an onFileChanged hook's result with ParseFileChangedResult
// (issue #1100). A JS plugin's hook result arrives as an *ordered.Map, since
// plugins keep key order (issue #1374), and the parser took only a
// map[string]interface{}: it returned nil, so invalidateByDependency and
// restart from a JS plugin were ignored.
//
// These run a real plugin's hook through the hook registry, as alloy dev
// does, and parse its result, for a JS plugin with and without Node.
//
// See PLAN.md → "Plugin Dependency Tracking — Targeted Incremental Rebuilds
// (issue #1100)".
var _ = Describe("A JS plugin's onFileChanged result (issue #1500)", func() {
	kinds := []struct {
		name, header string
		node         bool
	}{
		{"a JS plugin without Node", "", false},
		{"a Node plugin", "export const runtime = \"node\";\n", true},
	}

	// run loads a plugin whose onFileChanged returns ret, runs the hook as
	// alloy dev does, and parses its result.
	run := func(header string, node bool, ret string) *plugin.FileChangedResult {
		GinkgoHelper()
		if node {
			if _, err := exec.LookPath("node"); err != nil {
				Skip("node is not installed")
			}
		}
		dir := GinkgoT().TempDir()
		src := header + `export default function (alloy) {
  alloy.hook("onFileChanged", {}, (events) => (` + ret + `));
}
`
		Expect(os.WriteFile(filepath.Join(dir, "deps.js"), []byte(src), 0o644)).To(Succeed())
		reg := plugin.NewRegistry(dir)
		DeferCleanup(reg.Close)
		hooks := plugin.NewHookRegistry()
		Expect(reg.DiscoverPlugins()).To(Succeed())
		Expect(reg.LoadPlugins(hooks)).To(BeEmpty(), "sanity: the plugin loads")
		Expect(reg.LoadErrors()).To(BeEmpty(), "sanity: the plugin loads")

		events := []interface{}{map[string]interface{}{"Path": "elements/card.js", "ChangeType": 1, "IsRemove": false}}
		result, err := hooks.RunWithTimeout(plugin.OnFileChanged, events)
		Expect(err).NotTo(HaveOccurred())
		return plugin.ParseFileChangedResult(result)
	}

	for _, k := range kinds {
		k := k
		It("reads invalidateByDependency and restart from "+k.name, func() {
			parsed := run(k.header, k.node, `{ invalidateByDependency: ["elements/card.js", "elements/icon.js"], restart: true }`)
			Expect(parsed).NotTo(BeNil(), "the hook's result must be read, not ignored")
			Expect(parsed.InvalidateByDependency).To(Equal([]string{"elements/card.js", "elements/icon.js"}))
			Expect(parsed.Restart).To(BeTrue())
			Expect(parsed.Warnings).To(BeEmpty())
		})

		It("warns about values of the wrong type from "+k.name, func() {
			parsed := run(k.header, k.node, `{ invalidateByDependency: ["elements/card.js", 7], restart: "yes" }`)
			Expect(parsed).NotTo(BeNil(), "the hook's result must be read, not ignored")
			Expect(parsed.InvalidateByDependency).To(Equal([]string{"elements/card.js"}),
				"a non-string entry is dropped with a warning, as for a Go map")
			Expect(parsed.Restart).To(BeFalse(), "a non-boolean restart is dropped")
			Expect(parsed.Warnings).To(HaveLen(2))
		})

		It("ignores a result with neither field from "+k.name+" (guard)", func() {
			Expect(run(k.header, k.node, `{ other: 1 }`)).To(BeNil())
		})
	}
})
