package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── site.pages is the same list in every language (issue #1573) ────────
// On a single-language site, site.pages lists the content pages and no
// taxonomy pages. In a multi-language build, a later language's site.pages
// also listed the taxonomy pages of the languages built before it: the fr
// pages listed the en /tags/ and /tags/news/. Now every language lists the
// content pages of every language, and no taxonomy pages.
//
// See PLAN.md → "site.pages in a multi-language build (issue #1573)".

var _ = Describe("site.pages is the same list in every language (issue #1573)", func() {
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

	build := func(root string) {
		GinkgoHelper()
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
	}

	built := func(root, rel string) string {
		GinkgoHelper()
		b, err := os.ReadFile(filepath.Join(root, "_site", rel))
		Expect(err).NotTo(HaveOccurred(), "the build must write %s", rel)
		return string(b)
	}

	// newSite writes a site with a tags taxonomy whose layouts print every
	// URL in site.pages. Each page in content/ is tagged news.
	newSite := func(config string, pages ...string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: https://example.com\n"+config+"taxonomies:\n  tags: {}\n")
		list := `<html><body><p id="list">{% for p in site.pages %}{{ p.url }};{% endfor %}</p>{{ content }}</body></html>`
		write(root, "layouts/default.liquid", list)
		write(root, "layouts/taxonomies/tags.liquid", list)
		for _, rel := range pages {
			write(root, rel, "---\ntitle: Post\nlayout: default\ntags: [news]\n---\nPost\n")
		}
		build(root)
		return root
	}

	It("lists no taxonomy pages in any language", func() {
		root := newSite("languages:\n  en:\n    weight: 1\n    root: true\n  fr:\n    weight: 2\n",
			"content/en/post.md", "content/fr/post.md")

		for _, rel := range []string{
			"post/index.html", "tags/index.html", "tags/news/index.html",
			"fr/post/index.html", "fr/tags/index.html", "fr/tags/news/index.html",
		} {
			Expect(built(root, rel)).To(ContainSubstring(`<p id="list">/post/;/fr/post/;</p>`), rel)
		}
	})

	// Guard: a single-language site already lists no taxonomy pages.
	It("lists no taxonomy pages on a single-language site (guard)", func() {
		root := newSite("", "content/post.md")

		for _, rel := range []string{"post/index.html", "tags/index.html", "tags/news/index.html"} {
			Expect(built(root, rel)).To(ContainSubstring(`<p id="list">/post/;</p>`), rel)
		}
	})
})
