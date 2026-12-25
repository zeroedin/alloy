package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── One page per item, by language (issue #1658) ────────────────────────
// With perPage: 1 and a permalink template, content/fr/team.md built to
// /team/a/, without its language's prefix. Every other permalink gets it. So
// the same page in two languages stopped the build with a path conflict.
//
// See PLAN.md → "One page per item (issue #1658)".

var _ = Describe("One page per item on a site with languages (issue #1658)", func() {
	var binary string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
	})

	// build builds a site with a team page in English and French, one page
	// per member, and returns a function that reads a page of the output.
	build := func(languages string) func(string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write := func(rel, body string) {
			path := filepath.Join(root, rel)
			Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
			Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
		}
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\nlanguages: "+languages+"\n")
		write("layouts/default.liquid", "[{{ page.url }}] [{{ pagination.first }}] "+
			"[{{ pagination.previousPage }}] [{{ pagination.nextPage }}]")
		write("data/team.yaml", "- slug: a\n- slug: b\n- slug: c\n")
		for _, lang := range []string{"en", "fr"} {
			write("content/"+lang+"/team.md", "---\ntitle: Team\nlayout: default\n"+
				"pagination:\n  data: site.data.team\n  perPage: 1\n  as: member\n"+
				"permalink: \"/team/{{ member.slug }}/\"\n---\nx\n")
		}
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
		return func(page string) string {
			b, _ := os.ReadFile(filepath.Join(root, "_site", page, "index.html"))
			return string(b)
		}
	}

	It("puts them under their language's prefix, with the links between them", func() {
		page := build("{en: {root: true}, fr: {}}")
		Expect(page("team/b")).To(Equal("[/team/b/] [/team/a/] [/team/a/] [/team/c/]"))
		Expect(page("fr/team/b")).To(Equal("[/fr/team/b/] [/fr/team/a/] [/fr/team/a/] [/fr/team/c/]"))
	})

	It("does so for every language without root", func() {
		page := build("{en: {}, fr: {}}")
		Expect(page("en/team/a")).To(HavePrefix("[/en/team/a/]"))
		Expect(page("fr/team/a")).To(HavePrefix("[/fr/team/a/]"))
		Expect(page("team/a")).To(BeEmpty())
	})
})
