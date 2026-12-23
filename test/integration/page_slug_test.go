package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── page.slug is the page's slug wherever it's read (issue #1569) ──────
// page.slug gives the same value as the :slug permalink token: the front
// matter slug, else the slugified title, else the file name. That holds in
// a template permalink, in a layout and in a list of pages. Before, page.slug
// was empty unless front matter set slug, so a template permalink such as
// "/articles/{{ page.slug }}/" lost the slug.
//
// See PLAN.md → "page.slug (issue #1569)".

var _ = Describe("page.slug is the page's slug wherever it's read (issue #1569)", func() {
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

	newSite := func(layout string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: https://example.com\n")
		write(root, "layouts/default.liquid", layout)
		write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\nHome\n")
		return root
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

	const plain = "<html><body>{{ content }}</body></html>"

	Context("in a template permalink", func() {
		It("gives the slugified title when front matter sets no slug", func() {
			root := newSite(plain)
			write(root, "content/post.md", "---\ntitle: My First Post\nlayout: default\npermalink: \"/articles/{{ page.slug }}/\"\n---\nPost\n")
			build(root)

			Expect(filepath.Join(root, "_site", "articles", "my-first-post", "index.html")).To(BeAnExistingFile())
		})

		It("gives the file name when the page has no title", func() {
			root := newSite(plain)
			write(root, "content/release-notes.md", "---\nlayout: default\npermalink: \"/articles/{{ page.slug }}/\"\n---\nNotes\n")
			build(root)

			Expect(filepath.Join(root, "_site", "articles", "release-notes", "index.html")).To(BeAnExistingFile())
		})

		It("builds the same URL as the :slug token", func() {
			root := newSite(plain)
			write(root, "content/viaTemplate/_data.yaml", "permalink: \"/t/{{ page.slug }}/\"\n")
			write(root, "content/viaTemplate/a.md", "---\ntitle: Hello World\nlayout: default\n---\nA\n")
			write(root, "content/viaToken/_data.yaml", "permalink: \"/k/:slug/\"\n")
			write(root, "content/viaToken/a.md", "---\ntitle: Hello World\nlayout: default\n---\nA\n")
			build(root)

			Expect(filepath.Join(root, "_site", "k", "hello-world", "index.html")).To(BeAnExistingFile())
			Expect(filepath.Join(root, "_site", "t", "hello-world", "index.html")).To(BeAnExistingFile(),
				"PLAN.md lists {{ page.slug }} as the template equivalent of :slug")
		})
	})

	It("gives the slug in a layout", func() {
		root := newSite(`<html><body><p id="slug">[{{ page.slug }}]</p>{{ content }}</body></html>`)
		write(root, "content/post.md", "---\ntitle: My First Post\nlayout: default\n---\nPost\n")
		build(root)

		Expect(built(root, "post/index.html")).To(ContainSubstring(`<p id="slug">[my-first-post]</p>`))
	})

	It("gives each page's slug in a list of pages", func() {
		root := newSite(`<html><body><p id="list">{% for p in collections.blog %}{{ p.slug }};{% endfor %}</p>{{ content }}</body></html>`)
		write(root, "content/blog/_data.yaml", "permalink: \"/blog/:year/:slug/\"\n")
		write(root, "content/blog/one.md", "---\ntitle: First Post\nlayout: default\ndate: 2026-01-02\n---\nOne\n")
		write(root, "content/blog/two.md", "---\ntitle: Second Post\nlayout: default\ndate: 2026-01-01\nslug: custom\n---\nTwo\n")
		build(root)

		Expect(built(root, "index.html")).To(ContainSubstring(`<p id="list">first-post;custom;</p>`))
	})

	// Guards: a front matter slug still wins everywhere.
	It("keeps a front matter slug", func() {
		root := newSite(`<html><body><p id="slug">[{{ page.slug }}]</p>{{ content }}</body></html>`)
		write(root, "content/post.md", "---\ntitle: My First Post\nslug: chosen\nlayout: default\npermalink: \"/articles/{{ page.slug }}/\"\n---\nPost\n")
		build(root)

		Expect(built(root, "articles/chosen/index.html")).To(ContainSubstring(`<p id="slug">[chosen]</p>`))
	})
})
