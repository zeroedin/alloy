package integration_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── One language with root: true (issue #1624) ──────────────────────────
// A site with one language and root: true was built as if it had no
// languages: content/en/about.md went to /en/about/, there was no home page
// at /, and page.lang, site.language and folder collections were empty. It
// now builds as the root language of a site with several languages does.
//
// Such a site can also keep its pages in content/ itself, with no folder for
// the language. Then nothing changes.
//
// See PLAN.md → "One language with root: true (issue #1624)".

var _ = Describe("One language with root: true (issue #1624)", func() {
	var binary string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
	})

	const (
		config = "title: X\nbaseURL: http://localhost\ntaxonomies:\n  tags: {}\ncollections:\n  blog: {}\n"
		root   = "languages:\n  en:\n    root: true\n    strings:\n      hello: Hello\n"
		layout = "<p>[{{ page.url }}] [{{ page.lang }}] [{{ site.language.code }}] [{{ site.language.strings.hello }}]</p>\n" +
			"<p>blog: {% for p in collections.blog %}{{ p.url }};{% endfor %}</p>\n"
	)

	// build builds a site whose pages are in dir, and returns its HTML and
	// text files, and its page manifest.
	build := func(config, dir string) map[string]string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write := func(rel, body string) {
			path := filepath.Join(root, rel)
			Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
			Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
		}
		page := func(title, extra string) string {
			return "---\ntitle: " + title + "\nlayout: default\n" + extra + "---\nx\n"
		}
		write("alloy.config.yaml", config)
		write("layouts/default.liquid", layout)
		write("layouts/tags.liquid", layout)
		write(dir+"/index.md", page("Home", ""))
		write(dir+"/about.md", page("About", "tags: [news]\n"))
		write(dir+"/blog/post.md", page("Post", ""))
		write(dir+"/docs/_data.yaml", "permalink: \"/guide/:slug/\"\n")
		write(dir+"/docs/start.md", page("Start", ""))
		write(dir+"/blog/pic.txt", "a picture")

		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))

		files := map[string]string{}
		read := func(rel string) {
			b, err := os.ReadFile(filepath.Join(root, rel))
			Expect(err).NotTo(HaveOccurred())
			files[rel] = string(b)
		}
		Expect(filepath.WalkDir(filepath.Join(root, "_site"), func(path string, d fs.DirEntry, err error) error {
			if ext := filepath.Ext(path); err == nil && (ext == ".html" || ext == ".txt") {
				rel, _ := filepath.Rel(root, path)
				read(filepath.ToSlash(rel))
			}
			return err
		})).To(Succeed())
		read(".alloy/page-manifest.json")
		return files
	}

	It("builds its pages at the site's root", func() {
		files := build(config+root, "content/en")

		Expect(files).To(HaveKey("_site/index.html"), "the site needs a home page")
		Expect(files).To(HaveKey("_site/about/index.html"))
		Expect(files).To(HaveKey("_site/blog/post/index.html"))
		Expect(files).NotTo(HaveKey("_site/en/about/index.html"))
	})

	It("copies a file next to a page to where the page goes", func() {
		files := build(config+root, "content/en")
		Expect(files).To(HaveKeyWithValue("_site/blog/pic.txt", "a picture"))
		Expect(files).NotTo(HaveKey("_site/en/blog/pic.txt"))
	})

	It("gives templates the language", func() {
		Expect(build(config+root, "content/en")).To(HaveKeyWithValue("_site/about/index.html",
			ContainSubstring("<p>[/about/] [en] [en] [Hello]</p>")))
	})

	It("lists the pages of a folder collection", func() {
		Expect(build(config+root, "content/en")).To(HaveKeyWithValue("_site/index.html",
			ContainSubstring("<p>blog: /blog/post/;</p>")))
	})

	It("builds the same site as with a second language that has no pages", func() {
		Expect(build(config+root, "content/en")).To(Equal(build(config+root+"  fr: {}\n", "content/en")))
	})

	// Guards: what works today stays as it is.
	It("still takes pages from content/ when the language has no folder", func() {
		Expect(build(config+root, "content")).To(Equal(build(config, "content")))
	})

	It("still builds a language without root under its prefix", func() {
		files := build(config+"languages:\n  en: {}\n", "content/en")
		Expect(files).To(HaveKey("_site/en/about/index.html"))
		Expect(files).NotTo(HaveKey("_site/about/index.html"))
	})
})
