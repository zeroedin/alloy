package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── Translations of a paginated page (issue #1657) ──────────────────────
// page.translations matches pages by their path, and every page that
// pagination makes has the path of its source. So each one listed the others,
// in its own language, and all the pages of the other languages. A page's
// translations now have at most one page per other language: the one with the
// same page number.
//
// See PLAN.md → "Paginated pages (issue #1657)".

var _ = Describe("Translations of a paginated page (issue #1657)", func() {
	var binary string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
	})

	const paginated = "pagination:\n  data: site.data.%\n  perPage: 1\n  as: item\n"

	// translations builds a site with a list page in each language, with the
	// given front matter, and returns a function for the translations of the
	// page at a path in the output.
	translations := func(frontMatter map[string]string) func(string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write := func(rel, body string) {
			path := filepath.Join(root, rel)
			Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
			Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
		}
		config := "title: X\nbaseURL: http://localhost\nlanguages:\n"
		for i, lang := range []string{"en", "fr", "de"} {
			extra, ok := frontMatter[lang]
			if !ok {
				continue
			}
			config += "  " + lang + ": {weight: " + string(rune('1'+i)) + "}\n"
			write("content/"+lang+"/list.md", "---\ntitle: List\nlayout: default\n"+extra+"---\nx\n")
		}
		write("alloy.config.yaml", config)
		write("data/three.yaml", "- slug: a\n- slug: b\n- slug: c\n")
		write("data/two.yaml", "- slug: a\n- slug: b\n")
		write("layouts/default.liquid", "{% for t in page.translations %}{{ t.lang }} {{ t.url }};{% endfor %}")

		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
		return func(page string) string {
			GinkgoHelper()
			b, err := os.ReadFile(filepath.Join(root, "_site", page, "index.html"))
			Expect(err).NotTo(HaveOccurred())
			return string(b)
		}
	}
	over := func(data string) string { return strings.Replace(paginated, "%", data, 1) }

	It("matches each page with the one of the same number", func() {
		of := translations(map[string]string{"en": over("three"), "fr": over("three"), "de": over("three")})
		Expect(of("en/list")).To(Equal("fr /fr/list/;de /de/list/;"))
		Expect(of("en/list/page/2")).To(Equal("fr /fr/list/page/2/;de /de/list/page/2/;"))
		Expect(of("fr/list/page/3")).To(Equal("en /en/list/page/3/;de /de/list/page/3/;"))
	})

	It("leaves out a language with fewer pages", func() {
		of := translations(map[string]string{"en": over("three"), "fr": over("two")})
		Expect(of("en/list/page/2")).To(Equal("fr /fr/list/page/2/;"))
		Expect(of("en/list/page/3")).To(BeEmpty())
	})

	It("matches the first page with a page that isn't paginated", func() {
		of := translations(map[string]string{"en": over("three"), "fr": ""})
		Expect(of("fr/list")).To(Equal("en /en/list/;"))
		Expect(of("en/list")).To(Equal("fr /fr/list/;"))
		Expect(of("en/list/page/2")).To(BeEmpty())
	})
})
