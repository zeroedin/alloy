package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── A whole number as a page's sitemap priority (issue #1689) ───────────
// A page's front matter can set its priority in the sitemap. YAML and TOML
// read 1 as an integer, and only a number with a decimal point was used, so
// priority: 1 did nothing.
//
// See PLAN.md → "Built-in (no plugins needed)".

var _ = Describe("A whole number as a page's sitemap priority (issue #1689)", func() {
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
	build := func() (string, error) {
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	DescribeTable("gives the page the same priority as 1.0",
		func(frontMatter string) {
			write("alloy.config.yaml", "title: X\nbaseURL: https://example.com\n")
			write("layouts/default.liquid", "{{ content }}")
			write("content/index.md", frontMatter+"Home\n")
			out, err := build()
			Expect(err).NotTo(HaveOccurred(), "the build failed:\n%s", out)
			b, err := os.ReadFile(filepath.Join(root, "_site/sitemap.xml"))
			Expect(err).NotTo(HaveOccurred())
			Expect(string(b)).To(ContainSubstring("<priority>1.0</priority>"))
		},
		Entry("in YAML", "---\ntitle: Home\nsitemap:\n  priority: 1\n---\n"),
		Entry("in TOML", "+++\ntitle = \"Home\"\n[sitemap]\npriority = 1\n+++\n"),
		// Guard: a decimal works today.
		Entry("written as 1.0", "---\ntitle: Home\nsitemap:\n  priority: 1.0\n---\n"),
	)
})
