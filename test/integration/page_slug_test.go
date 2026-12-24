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

	Context("on pages whose slug comes from elsewhere", func() {
		const shown = `<html><body><p id="slug">[{{ page.slug }}]</p>{{ content }}</body></html>`

		It("matches :slug when directory data sets the title", func() {
			root := newSite(shown)
			write(root, "content/blog/_data.yaml", "title: Shared Title\npermalink: \"/blog/:slug/\"\n")
			write(root, "content/blog/post.md", "---\nlayout: default\n---\nPost\n")
			build(root)

			Expect(built(root, "blog/post/index.html")).To(ContainSubstring(`<p id="slug">[post]</p>`),
				"page.slug is the same value as the :slug in the page's URL")
		})

		It("gives a paginated page the slug of its own title", func() {
			root := newSite(shown)
			write(root, "data/people.yaml", "- name: Alpha\n- name: Beta\n")
			write(root, "content/people.md", "---\ntitle: \"Person {{ person.name }}\"\nlayout: default\npagination:\n  data: site.data.people\n  perPage: 1\n  as: person\npermalink: \"/people/{{ person.name | slugify }}/\"\n---\nPerson\n")
			build(root)

			Expect(built(root, "people/alpha/index.html")).To(ContainSubstring(`<p id="slug">[person-alpha]</p>`))
			Expect(built(root, "people/beta/index.html")).To(ContainSubstring(`<p id="slug">[person-beta]</p>`))
		})

		Context("on pagination pages of a page with no title, under directory data that sets one", func() {
			// content/_data.yaml sets title: News, and content/posts.md has
			// no title, so its :slug is its file name: posts.
			paged := func(perPage string) string {
				GinkgoHelper()
				root := newSite(`<html><body><p id="slug">[{{ page.slug }}]</p>` +
					`<p id="list">{% for p in site.pages %}{% if p.url contains "/posts/" %}{{ p.url }}={{ p.slug }};{% endif %}{% endfor %}</p>{{ content }}</body></html>`)
				write(root, "content/_data.yaml", "title: News\npermalink: \"/:slug/\"\n")
				write(root, "data/items.yaml", "- name: A\n- name: B\n- name: C\n")
				write(root, "content/posts.md", "---\nlayout: default\npagination:\n  data: site.data.items\n  perPage: "+perPage+"\n  as: items\n---\nPosts\n")
				build(root)
				return root
			}

			It("gives each page of a list the page's slug", func() {
				root := paged("2")
				for _, rel := range []string{"posts/index.html", "posts/page/2/index.html"} {
					got := built(root, rel)
					Expect(got).To(ContainSubstring(`<p id="slug">[posts]</p>`), rel)
					Expect(got).To(ContainSubstring(`/posts/=posts;`), rel)
					Expect(got).To(ContainSubstring(`/posts/page/2/=posts;`), rel)
				}
			})

			It("gives each page of one item the page's slug", func() {
				root := paged("1")
				for _, rel := range []string{"posts/index.html", "posts/page/2/index.html", "posts/page/3/index.html"} {
					got := built(root, rel)
					Expect(got).To(ContainSubstring(`<p id="slug">[posts]</p>`), rel)
					Expect(got).To(ContainSubstring(`/posts/=posts;`), rel)
					Expect(got).To(ContainSubstring(`/posts/page/3/=posts;`), rel)
				}
			})
		})

		It("gives taxonomy pages their slug", func() {
			root := newSite(plain)
			write(root, "alloy.config.yaml", "title: X\nbaseURL: https://example.com\ntaxonomies:\n  tags: {}\n")
			write(root, "layouts/taxonomies/tags.liquid", `<html><body><p id="slug">[{{ page.slug }}]</p></body></html>`)
			write(root, "content/post.md", "---\ntitle: Post\nlayout: default\ntags: [news]\n---\nPost\n")
			build(root)

			Expect(built(root, "tags/index.html")).To(ContainSubstring(`<p id="slug">[tags]</p>`))
			Expect(built(root, "tags/news/index.html")).To(ContainSubstring(`<p id="slug">[news]</p>`))
		})

		It("gives every page in site.pages a slug in a multi-language build", func() {
			root := GinkgoT().TempDir()
			write(root, "alloy.config.yaml", "title: X\nbaseURL: https://example.com\n"+
				"languages:\n  en:\n    weight: 1\n    root: true\n  fr:\n    weight: 2\n"+
				"taxonomies:\n  tags: {}\n")
			list := `<html><body><p id="list">{% for p in site.pages %}{{ p.url }}={{ p.slug }};{% endfor %}</p>{{ content }}</body></html>`
			write(root, "layouts/default.liquid", list)
			write(root, "layouts/taxonomies/tags.liquid", list)
			write(root, "content/en/post.md", "---\ntitle: Post\nlayout: default\ntags: [news]\n---\nPost\n")
			write(root, "content/fr/post.md", "---\ntitle: Post\nlayout: default\ntags: [news]\n---\nPost\n")
			build(root)

			for _, rel := range []string{"post/index.html", "fr/post/index.html", "fr/tags/index.html", "fr/tags/news/index.html"} {
				got := built(root, rel)
				Expect(got).To(ContainSubstring(`/fr/post/=post;`), "sanity: %s lists pages", rel)
				Expect(got).NotTo(ContainSubstring(`=;`), "%s lists a page with an empty slug", rel)
			}
		})

		It("gives the slug a content hook set", func() {
			root := newSite(`<html><body><p id="slug">[{{ page.slug }}]</p>` +
				`<p id="list">{% for p in site.pages %}{% if p.title == "Post" %}{{ p.slug }}{% endif %}{% endfor %}</p>{{ content }}</body></html>`)
			write(root, "plugins/slug.js", "export default function(alloy) {\n"+
				"  alloy.hook(\"onContentLoaded\", { pages: true, pageFields: [\"*\"] }, (pages) => {\n"+
				"    for (const p of pages) { if (p.frontMatter.title === \"Post\") p.frontMatter.slug = \"custom\"; }\n"+
				"    return pages;\n"+
				"  });\n"+
				"}\n")
			write(root, "content/post.md", "---\ntitle: Post\nslug: original\nlayout: default\n---\nPost\n")
			build(root)

			got := built(root, "post/index.html")
			Expect(got).To(ContainSubstring(`<p id="slug">[custom]</p>`))
			Expect(got).To(ContainSubstring(`<p id="list">custom</p>`))
		})
	})

	// A number slug, such as slug: 2024, counts as its text everywhere: in
	// page.slug, in a template permalink and in the :slug token.
	Context("with a number slug", func() {
		const shown = `<html><body><p id="slug">[{{ page.slug }}]</p>{{ content }}</body></html>`

		It("gives the number in a template permalink and a layout", func() {
			root := newSite(shown)
			write(root, "content/post.md", "---\ntitle: Hello There\nslug: 2024\nlayout: default\npermalink: \"/t/{{ page.slug }}/\"\n---\nPost\n")
			build(root)

			Expect(built(root, "t/2024/index.html")).To(ContainSubstring(`<p id="slug">[2024]</p>`))
		})

		It("gives the number in the :slug token and a list of pages", func() {
			root := newSite(`<html><body><p id="slug">[{{ page.slug }}]</p><p id="list">{% for p in collections.blog %}{{ p.slug }};{% endfor %}</p>{{ content }}</body></html>`)
			write(root, "content/blog/_data.yaml", "permalink: \"/blog/:year/:slug/\"\n")
			write(root, "content/blog/post.md", "---\ntitle: Hello There\nslug: 2024\nlayout: default\ndate: 2026-01-02\n---\nPost\n")
			build(root)

			got := built(root, "blog/2026/2024/index.html")
			Expect(got).To(ContainSubstring(`<p id="slug">[2024]</p>`))
			Expect(got).To(ContainSubstring(`<p id="list">2024;</p>`))
		})
	})

	// A plugin's number slug counts as its text too. A hook's numbers don't
	// go through the front matter reader (issue #1600).
	Context("with a number slug from a plugin", func() {
		const shown = `<html><body><p id="slug">[{{ page.slug }}]</p>` +
			`<p id="list">{% for p in site.pages %}{% if p.title == "Hello" %}{{ p.slug }}{% endif %}{% endfor %}</p>{{ content }}</body></html>`

		It("gives the number on a page onPagesReady adds", func() {
			root := newSite(shown)
			write(root, "plugins/add.js", "export default function(alloy) {\n"+
				"  alloy.hook(\"onPagesReady\", { pages: true, pageFields: [\"*\"] }, (payload) => {\n"+
				"    payload.pages.push({ path: \"demo.md\", url: \"/demo/\", frontMatter: { title: \"Hello\", slug: 2024, layout: \"default\" }, content: \"Demo\" });\n"+
				"    return payload;\n"+
				"  });\n"+
				"}\n")
			build(root)

			got := built(root, "demo/index.html")
			Expect(got).To(ContainSubstring(`<p id="slug">[2024]</p>`))
			Expect(got).To(ContainSubstring(`<p id="list">2024</p>`))
		})

		It("gives the number an onContentLoaded hook sets", func() {
			root := newSite(shown)
			write(root, "plugins/slug.js", "export default function(alloy) {\n"+
				"  alloy.hook(\"onContentLoaded\", { pages: true, pageFields: [\"*\"] }, (pages) => {\n"+
				"    for (const p of pages) { if (p.frontMatter.title === \"Hello\") p.frontMatter.slug = 2024; }\n"+
				"    return pages;\n"+
				"  });\n"+
				"}\n")
			write(root, "content/post.md", "---\ntitle: Hello\nlayout: default\n---\nPost\n")
			build(root)

			got := built(root, "post/index.html")
			Expect(got).To(ContainSubstring(`<p id="slug">[2024]</p>`))
			Expect(got).To(ContainSubstring(`<p id="list">2024</p>`))
		})
	})

	// Guards: a front matter slug still wins everywhere.
	It("keeps a front matter slug", func() {
		root := newSite(`<html><body><p id="slug">[{{ page.slug }}]</p>{{ content }}</body></html>`)
		write(root, "content/post.md", "---\ntitle: My First Post\nslug: chosen\nlayout: default\npermalink: \"/articles/{{ page.slug }}/\"\n---\nPost\n")
		build(root)

		Expect(built(root, "articles/chosen/index.html")).To(ContainSubstring(`<p id="slug">[chosen]</p>`))
	})
})
