package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── A term's URL in taxonomy.terms (issue #1778) ────────────────────────
// A taxonomy's index page links to its terms with term.url. That was always
// /<taxonomy>/<term>/, also when the taxonomy has a permalink of its own or
// the page is in a language with a prefix, so the links were broken.
//
// See PLAN.md → "A term's URL (issue #1778)".

var _ = Describe("A term's URL in taxonomy.terms (issue #1778)", func() {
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

	// Each term's page shows its own URL, and the index links to them.
	site := func(config string) {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: https://example.com\n"+config)
		write("layouts/default.liquid", "{{ content }}")
		write("layouts/tags.liquid", `{% if taxonomy.term %}at=[{{ page.url }}]{% else %}`+
			`{% for term in taxonomy.terms %}<a href="{{ term.url }}">{{ term.name }}</a>{% endfor %}{% endif %}`)
	}
	const post = "---\ntitle: Post\ntags: [Go Tips]\n---\nx\n"

	It("follows the taxonomy's permalink", func() {
		site("taxonomies:\n  tags:\n    layout: tags\n    permalink: /topics/:slug/\n")
		write("content/post.md", post)

		build("--fail-on-broken-links")
		Expect(output("topics/go-tips/index.html")).To(ContainSubstring("at=[/topics/go-tips/]"))
		Expect(output("tags/index.html")).To(ContainSubstring(`<a href="/topics/go-tips/">Go Tips</a>`))
	})

	It("has the language's prefix", func() {
		site("languages:\n  en: {root: true}\n  fr: {}\ntaxonomies:\n  tags:\n    layout: tags\n")
		write("content/en/post.md", post)
		write("content/fr/post.md", post)

		build("--fail-on-broken-links")
		Expect(output("tags/index.html")).To(ContainSubstring(`<a href="/tags/go-tips/">Go Tips</a>`))
		Expect(output("fr/tags/go-tips/index.html")).To(ContainSubstring("at=[/fr/tags/go-tips/]"))
		Expect(output("fr/tags/index.html")).To(ContainSubstring(`<a href="/fr/tags/go-tips/">Go Tips</a>`))
	})

	It("follows both", func() {
		site("languages:\n  en: {root: true}\n  fr: {}\ntaxonomies:\n  tags:\n    layout: tags\n    permalink: /topics/:slug/\n")
		write("content/fr/post.md", post)
		write("content/en/post.md", post)

		build("--fail-on-broken-links")
		Expect(output("fr/tags/index.html")).To(ContainSubstring(`<a href="/fr/topics/go-tips/">Go Tips</a>`))
	})

	// Guard: without either, the URL stays as it was.
	It("is /<taxonomy>/<term>/ otherwise", func() {
		site("taxonomies:\n  tags:\n    layout: tags\n")
		write("content/post.md", post)

		build("--fail-on-broken-links")
		Expect(output("tags/index.html")).To(ContainSubstring(`<a href="/tags/go-tips/">Go Tips</a>`))
	})
})
