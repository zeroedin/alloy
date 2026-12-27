package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── Paths from addOutputs (issue #1729) ───────────────────────────────────
// A plugin can name a file it writes as feed.json, ./feed.json or
// /feed.json. All three mean the same file.
//
// See PLAN.md → "Conflict Detection", onBeforeValidation.

var _ = Describe("Paths from addOutputs (issue #1729)", func() {
	var binary, root string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
		root = GinkgoT().TempDir()
	})

	write := func(rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	// build builds a site that links to /feed.json, with a plugin that adds
	// path. A broken link fails the build.
	build := func(path string) (string, error) {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: https://example.com\n")
		write("layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write("content/index.md", "---\ntitle: Home\n---\n[feed](/feed.json)\n")
		write("plugins/feed.js", "export default function (alloy) {\n"+
			"  alloy.hook('onBeforeValidation', {}, () => ({ addOutputs: { '"+path+"': 'plugin:feed' } }));\n}\n")
		cmd := exec.Command(binary, "build", "--fail-on-broken-links")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	DescribeTable("finds a conflict with a file in static/",
		func(path string) {
			write("static/feed.json", "{}")
			out, err := build(path)
			Expect(err).To(HaveOccurred(), "two sources write _site/feed.json:\n%s", out)
			Expect(out).To(ContainSubstring("feed.json is claimed by"))
			Expect(out).To(ContainSubstring("plugin:feed"))
			Expect(out).To(ContainSubstring("static/feed.json"))
		},
		Entry("for feed.json", "feed.json"),
		Entry("for ./feed.json", "./feed.json"),
		Entry("for /feed.json", "/feed.json"),
	)

	DescribeTable("takes a link to the file as good",
		func(path string) {
			out, err := build(path)
			Expect(err).NotTo(HaveOccurred(), "%s", out)
		},
		Entry("for feed.json", "feed.json"),
		Entry("for ./feed.json", "./feed.json"),
		Entry("for /feed.json", "/feed.json"),
	)
})
