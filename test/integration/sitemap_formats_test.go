package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── sitemap: false in every config format (issue #1688) ─────────────────
// The config's sitemap takes a boolean or an object. Only YAML read the
// boolean: in a TOML or JSON config it stopped the build with a type error.
//
// See PLAN.md → "Built-in (no plugins needed)".

var _ = Describe("sitemap as a boolean in every config format (issue #1688)", func() {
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

	const (
		tomlSite = "title = \"X\"\nbaseURL = \"https://example.com\"\n"
		jsonSite = `{"title": "X", "baseURL": "https://example.com", `
	)

	DescribeTable("builds the site",
		func(file, config string, sitemap bool) {
			write(file, config)
			write("layouts/default.liquid", "{{ content }}")
			write("content/index.md", "---\ntitle: Home\n---\nHome\n")
			out, err := build()
			Expect(err).NotTo(HaveOccurred(), "the build failed:\n%s", out)
			Expect(filepath.Join(root, "_site/index.html")).To(BeAnExistingFile())
			if sitemap {
				Expect(filepath.Join(root, "_site/sitemap.xml")).To(BeAnExistingFile())
			} else {
				Expect(filepath.Join(root, "_site/sitemap.xml")).NotTo(BeAnExistingFile())
			}
		},
		Entry("false in TOML", "alloy.config.toml", tomlSite+"sitemap = false\n", false),
		Entry("true in TOML", "alloy.config.toml", tomlSite+"sitemap = true\n", true),
		Entry("false in JSON", "alloy.config.json", jsonSite+`"sitemap": false}`, false),
		Entry("true in JSON", "alloy.config.json", jsonSite+`"sitemap": true}`, true),
		// Guards: the object works in both today.
		Entry("an object in TOML", "alloy.config.toml", tomlSite+"[sitemap]\npriority = 0.5\n", true),
		Entry("an object in JSON", "alloy.config.json", jsonSite+`"sitemap": {"priority": 0.5}}`, true),
	)
})
