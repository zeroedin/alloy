package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── Broken links that the check missed (issue #1719) ─────────────────────
// The links on a .htm page count like those on a .html page. A link to a
// file with a slash at the end goes nowhere: servers give 404 for it.
//
// See PLAN.md → "Broken internal links (issue #1561)".

var _ = Describe("Broken links that the check missed (issue #1719)", func() {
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

	// build builds a site whose home page has body, and returns the output.
	build := func(body string) string {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: https://example.com\n")
		write("layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write("static/logo.svg", "<svg/>")
		write("content/index.md", "---\ntitle: Home\n---\n"+body+"\n")
		write("content/about.md", "---\ntitle: About\n---\nAbout\n")
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), "a broken link is a warning, so the build passes:\n%s", out)
		return string(out)
	}

	It("warns about a broken link on a .htm page", func() {
		write("content/guide.md", "---\ntitle: Guide\npermalink: /guide.htm\n---\n[nowhere](/nowhere/)\n")
		out := build("Home")
		Expect(filepath.Join(root, "_site", "guide.htm")).To(BeAnExistingFile())
		Expect(out).To(ContainSubstring("broken link to /nowhere/, from 1 page"))
		Expect(out).To(ContainSubstring("content/guide.md"))
	})

	It("warns about a link to a file with a slash at the end", func() {
		Expect(build("[logo](/logo.svg/)")).To(ContainSubstring("broken link to /logo.svg/, from 1 page"))
	})

	It("accepts a file without the slash, and a folder with or without it", func() {
		// A page's folder can have a dot in its name.
		write("content/v1.2.md", "---\ntitle: Version\npermalink: /v1.2/\n---\nVersion\n")
		Expect(build("[a](/logo.svg) [b](/about/) [c](/about) [d](/v1.2/) [e](/v1.2) [f](/)")).
			NotTo(ContainSubstring("broken link"))
	})
})
