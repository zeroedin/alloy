package integration_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── Relative links on an alias (issue #1728) ──────────────────────────────
// An alias has its page's HTML at another URL, so a relative link can work
// on the page and go nowhere from the alias. That gets a warning too.
//
// See PLAN.md → "Broken internal links (issue #1561)".

var _ = Describe("Relative links on an alias (issue #1728)", func() {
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

	// build builds a site whose page /about/ has an image next to it, the
	// given aliases and body. It returns the output and the broken links.
	build := func(aliases, body string) (string, []linkWarning) {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: https://example.com\n")
		write("layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write("content/team.md", "---\ntitle: Team\n---\nTeam\n")
		write("content/about/me.png", "png")
		write("content/about/index.md", "---\ntitle: About\naliases: "+aliases+"\n---\n"+body+"\n")
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), "a broken link is a warning, so the build passes:\n%s", out)
		b, err := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
		Expect(err).NotTo(HaveOccurred())
		var report struct {
			Warnings []linkWarning `json:"warnings"`
		}
		Expect(json.Unmarshal(b, &report)).To(Succeed())
		return string(out), report.Warnings
	}

	It("warns about one that goes nowhere from the alias, and names the alias", func() {
		out, warnings := build(`["/who/is/this/"]`, "![me](me.png)")
		Expect(warnings).To(ConsistOf(linkWarning{
			Stage: "links", Page: "content/about/index.md", URL: "/who/is/this/",
			Link: "me.png", Target: "/who/is/this/me.png",
		}))
		Expect(out).To(ContainSubstring("broken link to /who/is/this/me.png, from 1 page"))
		Expect(out).To(ContainSubstring("/who/is/this/ (content/about/index.md): me.png"))
	})

	It("counts a link that is broken from both once, for the page", func() {
		out, warnings := build(`["/who/", "/us/"]`, "[gone](/gone/) [team](../team/)")
		Expect(warnings).To(ConsistOf(linkWarning{
			Stage: "links", Page: "content/about/index.md", URL: "/about/", Link: "/gone/", Target: "/gone/",
		}))
		Expect(out).To(ContainSubstring("broken link to /gone/, from 1 page"))
	})
})
