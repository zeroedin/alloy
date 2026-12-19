package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── A render hook keeps the author's HTML (issue #1524) ───────────────────
// A site with a table render hook showed a <br> in a table cell as text:
// markup.inner escaped the author's HTML whatever the site's setting. It now
// follows content.markdown.goldmark.unsafe, as the rest of the page does.
//
// This drives the real binary: the setting comes from the site's config, and
// the hook from a file in layouts/_markup/.
//
// See PLAN.md → "Render hooks keep the author's HTML in markup.inner
// (issue #1524)".
var _ = Describe("A table render hook and HTML in a cell (issue #1524)", func() {
	var binary string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
	})

	write := func(root, rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	// build writes a site whose page has a table cell with a <br>, and a
	// table hook that wraps every table, then returns the built page.
	build := func(config string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\n"+config)
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "layouts/_markup/render-table.liquid", `<div class="table-scroll">{{ markup.inner }}</div>`)
		write(root, "content/index.md", "---\ntitle: Home\n---\n| Format | Example |\n|---|---|\n| YAML | one<br>two |\n")

		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Expect(err).NotTo(HaveOccurred())
		Eventually(session, 60*time.Second).Should(gexec.Exit(0))
		page, err := os.ReadFile(filepath.Join(root, "_site", "index.html"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(page)).To(ContainSubstring(`class="table-scroll"`), "sanity: the table hook ran")
		return string(page)
	}

	It("keeps a <br> in a table cell as a line break", func() {
		page := build("")
		Expect(page).To(ContainSubstring("<td>one<br>two</td>"))
		Expect(page).NotTo(ContainSubstring("&lt;br"), "the <br> must not show as text")
	})

	It("leaves the <br> out when unsafe is false", func() {
		page := build("content:\n  markdown:\n    goldmark:\n      unsafe: false\n")
		Expect(page).To(ContainSubstring("<td>one<!-- raw HTML omitted -->two</td>"))
		Expect(page).NotTo(ContainSubstring("&lt;br"), "the <br> must not show as text")
	})
})
