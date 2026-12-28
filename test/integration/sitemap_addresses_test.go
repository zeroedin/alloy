package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── A page's address in sitemap.xml (issue #1779) ───────────────────────
// sitemap.xml had https://example.com/f.html/ for a page at /f.html,
// https://example.comabout/ for one with permalink: about/, and the homepage
// for a page with permalink: false.
//
// See PLAN.md → "A page's address in the sitemap (issue #1779)".

var _ = Describe("A page's address in sitemap.xml (issue #1779)", func() {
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
	build := func(args ...string) {
		GinkgoHelper()
		cmd := exec.Command(binary, append([]string{"build"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), "the build failed:\n%s", out)
	}
	output := func(rel string) string {
		GinkgoHelper()
		b, err := os.ReadFile(filepath.Join(root, "_site", rel))
		Expect(err).NotTo(HaveOccurred())
		return string(b)
	}

	// addresses builds a site whose one page has permalink, and returns what
	// sitemap.xml lists.
	addresses := func(permalink string) string {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: https://example.com\n")
		write("layouts/default.liquid", "at=[{{ page.url }}]")
		write("content/a.md", "---\ntitle: A\n"+permalink+"---\nx\n")
		build()
		return output("sitemap.xml")
	}

	DescribeTable("is where the page is",
		func(permalink, address string) {
			Expect(addresses(permalink)).To(ContainSubstring("<loc>" + address + "</loc>"))
		},
		Entry("for a file", "permalink: /f.html\n", "https://example.com/f.html"),
		Entry("for another type of file", "permalink: /feed.xml\n", "https://example.com/feed.xml"),
		Entry("without a slash first", "permalink: about/\n", "https://example.com/about/"),
		// Guards: these are right today.
		Entry("for a folder", "permalink: /about/\n", "https://example.com/about/"),
		Entry("for a folder without a slash last", "permalink: /about\n", "https://example.com/about/"),
		Entry("without a permalink", "", "https://example.com/a/"),
	)

	It("leaves out a page that isn't written", func() {
		Expect(addresses("permalink: false\n")).NotTo(ContainSubstring("<loc>"))
	})

	It("adds the first slash to page.url too", func() {
		addresses("permalink: about/\n")
		Expect(output("about/index.html")).To(ContainSubstring("at=[/about/]"))
	})
})
