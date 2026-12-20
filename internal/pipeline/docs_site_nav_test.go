package pipeline_test

import (
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/pipeline"
)

// ── The docs site's sidebar and pager (issue #1530) ──────────────────────
// A docs page marks itself in the sidebar, and ends with links to the
// previous and next page in the sidebar's order: sections by
// nav_section_weight, then pages by nav_weight.
//
// The pages here are made up, and named so that path order (alpha, zeta,
// then beta) differs from sidebar order (zeta, alpha, beta). The sidebar
// and pager templates are the docs site's real ones.
var _ = Describe("the docs site's sidebar and pager", Ordered, ContinueOnFailure, func() {
	var rendered map[string]string

	BeforeAll(func() {
		repo := func(rel string) string {
			GinkgoHelper()
			b, err := os.ReadFile(filepath.Join("..", "..", rel))
			Expect(err).NotTo(HaveOccurred())
			return string(b)
		}
		doc := func(title, section string, sectionWeight, weight string) string {
			return "---\nlayout: doc\ntitle: " + title + "\nnav_section: " + section +
				"\nnav_section_weight: " + sectionWeight + "\nnav_weight: " + weight + "\n---\n" + title
		}
		page := `{% include "partials/sidebar" %}<main>{{ content }}</main>{% include "partials/pager" %}`
		content := map[string]string{
			"content/guide/zeta.md":           doc("Zeta First", "Start", "1", "1"),
			"content/guide/alpha.md":          doc("Alpha Second", "Start", "1", "2"),
			"content/ref/beta.md":             doc("Beta Third", "Reference", "2", "1"),
			"content/notes/v1.md":             "---\nlayout: release\ntitle: Note\n---\nNote",
			"layouts/partials/sidebar.liquid": repo("docs/layouts/partials/sidebar.liquid"),
			"layouts/partials/pager.liquid":   repo("docs/layouts/partials/pager.liquid"),
			"layouts/doc.liquid":              page,
			"layouts/release.liquid":          page,
		}
		cfg := &config.Config{
			Title:   "Docs Nav",
			BaseURL: "https://example.com",
			Build:   config.BuildConfig{Output: "_site"},
		}
		result, err := pipeline.BuildWithContent(cfg, content, pipeline.BuildOptions{CaptureRenderedContent: true})
		Expect(err).NotTo(HaveOccurred())
		rendered = result.RenderedContent
		for _, key := range []string{"guide/zeta.md", "guide/alpha.md", "ref/beta.md", "notes/v1.md"} {
			Expect(rendered).To(HaveKey(key))
		}
	})

	It("marks only the current page in the sidebar", func() {
		for key, link := range map[string]string{
			"guide/zeta.md":  `<a href="/guide/zeta/" aria-current="page">Zeta First</a>`,
			"guide/alpha.md": `<a href="/guide/alpha/" aria-current="page">Alpha Second</a>`,
			"ref/beta.md":    `<a href="/ref/beta/" aria-current="page">Beta Third</a>`,
		} {
			Expect(rendered[key]).To(ContainSubstring(link), key)
			Expect(strings.Count(rendered[key], `aria-current="page"`)).To(Equal(1), key)
		}
	})

	It("links the previous and next page in sidebar order, across sections", func() {
		alpha := rendered["guide/alpha.md"]
		Expect(alpha).To(ContainSubstring(`<a class="pager-prev" href="/guide/zeta/" rel="prev"><small>Previous</small><span>Zeta First</span></a>`))
		Expect(alpha).To(ContainSubstring(`<a class="pager-next" href="/ref/beta/" rel="next"><small>Next</small><span>Beta Third</span></a>`))
	})

	It("leaves out Previous on the first page and Next on the last", func() {
		zeta := rendered["guide/zeta.md"]
		Expect(zeta).NotTo(ContainSubstring("pager-prev"))
		Expect(zeta).To(ContainSubstring(`<a class="pager-next" href="/guide/alpha/" rel="next">`))

		beta := rendered["ref/beta.md"]
		Expect(beta).To(ContainSubstring(`<a class="pager-prev" href="/guide/alpha/" rel="prev">`))
		Expect(beta).NotTo(ContainSubstring("pager-next"))
	})

	It("gives a page that isn't in the sidebar no marker and no pager", func() {
		note := rendered["notes/v1.md"]
		Expect(note).To(ContainSubstring("Note"))
		Expect(note).NotTo(ContainSubstring(`aria-current`))
		Expect(note).NotTo(ContainSubstring(`class="pager"`))
	})
})
