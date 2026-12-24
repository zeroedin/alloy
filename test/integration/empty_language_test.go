package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── A language with no settings (issue #1656) ───────────────────────────
// Every setting of a language is optional, but "en:" with nothing after it
// crashed the build with a nil pointer panic. It now means the same as
// "en: {}".
//
// See PLAN.md → "A language with no settings (issue #1656)".

var _ = Describe("A language with no settings (issue #1656)", func() {
	var binary string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
	})

	// build builds a site with languages in its config, and returns its
	// English and French pages.
	build := func(languages string) []string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write := func(rel, body string) {
			path := filepath.Join(root, rel)
			Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
			Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
		}
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\nlanguages:\n"+languages)
		write("layouts/default.liquid", "[{{ page.url }}] [{{ site.language.code }}] [{{ site.title }}]"+
			"{% for t in page.translations %} {{ t.url }}{% endfor %}")
		for _, lang := range []string{"en", "fr"} {
			write("content/"+lang+"/about.md", "---\ntitle: About\nlayout: default\n---\nx\n")
		}
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
		var pages []string
		for _, lang := range []string{"en", "fr"} {
			b, err := os.ReadFile(filepath.Join(root, "_site", lang, "about/index.html"))
			Expect(err).NotTo(HaveOccurred())
			pages = append(pages, string(b))
		}
		return pages
	}

	It("builds under its prefix, with the site's title", func() {
		Expect(build("  en:\n  fr:\n    title: Mon site\n    weight: 2\n")).To(Equal([]string{
			"[/en/about/] [en] [X] /fr/about/",
			"[/fr/about/] [fr] [Mon site] /en/about/",
		}))
	})

	It("builds a site where no language has settings", func() {
		Expect(build("  en:\n  fr:\n")).To(Equal(build("  en: {}\n  fr: {}\n")))
	})
})
