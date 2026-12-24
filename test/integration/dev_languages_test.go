package integration_test

import (
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// ── alloy dev rebuilds on a multilingual site (issue #1625) ─────────────
// A rebuild ignored the languages: it wrote content/en/about.md to
// /en/about/ though en is the root language, wrote a French post over the
// English one when a _data.yaml sets the permalink, and left page.lang
// empty. After an edit, the site must be what alloy build makes from the
// same files.
//
// See PLAN.md → "Rebuilds on a multilingual site (issue #1625)".

var _ = Describe("alloy dev rebuilds on a multilingual site (issue #1625)", func() {
	var binary string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
	})

	const layout = "<p>[{{ page.url }}] [{{ page.lang }}] [{{ site.language.code }}] {{ content }}</p>\n" +
		"<p>posts: {% for p in collections.blog %}{{ p.url }};{% endfor %}</p>\n" +
		"<p>translations: {% for t in page.translations %}{{ t.lang }} {{ t.url }};{% endfor %}</p>\n"

	write := func(root, rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	page := func(title, extra, body string) string {
		return "---\ntitle: " + title + "\nlayout: default\n" + extra + "---\n" + body + "\n"
	}

	newSite := func() string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\ncollections:\n  blog: {}\n"+
			"languages:\n  en:\n    root: true\n  fr: {}\n")
		write(root, "layouts/default.liquid", layout)
		for _, lang := range []string{"en", "fr"} {
			write(root, "content/"+lang+"/about.md", page("About", "", "About"))
			write(root, "content/"+lang+"/other.md", page("Other", "", "Other"))
			write(root, "content/"+lang+"/blog/_data.yaml", "permalink: \"/news/:slug/\"\n")
			write(root, "content/"+lang+"/blog/post.md", page("Post", "date: 2026-01-02\n", "Post"))
		}
		// The folder decides a page's language, not its front matter.
		write(root, "content/en/french.md", page("French", "lang: fr\npermalink: /french/\n", "French"))
		return root
	}

	// output is every page in root's output, and the page manifest.
	output := func(root string) map[string]string {
		GinkgoHelper()
		files := map[string]string{}
		read := func(path string) {
			rel, err := filepath.Rel(root, path)
			Expect(err).NotTo(HaveOccurred())
			b, _ := os.ReadFile(path) // a rebuild can be writing it
			files[filepath.ToSlash(rel)] = string(b)
		}
		filepath.WalkDir(filepath.Join(root, "_site"), func(path string, d fs.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(path, ".html") {
				read(path)
			}
			return nil
		})
		read(filepath.Join(root, ".alloy", "page-manifest.json"))
		return files
	}

	// built is what alloy build makes from the site after edit.
	built := func(edit func(root string)) map[string]string {
		GinkgoHelper()
		root := newSite()
		edit(root)
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
		return output(root)
	}

	// dev runs alloy dev in root until the watcher reports a change.
	// "Serving at" prints before the watcher has registered its folders, so
	// this rewrites a page as it is until then.
	dev := func(root string) {
		GinkgoHelper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		out := gbytes.NewBuffer()
		cmd := exec.Command(binary, "dev", "--port", fmt.Sprint(port))
		cmd.Dir = root
		session, err := gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
		Expect(output(root)).To(Equal(built(func(string) {})), "the startup build is right")
		Eventually(func() bool {
			write(root, "content/fr/other.md", page("Other", "", "Other"))
			return strings.Contains(string(out.Contents()), "rebuilding")
		}, 15*time.Second, 250*time.Millisecond).Should(BeTrue(), "the watcher must report a change first")
	}

	DescribeTable("gives the site alloy build makes", func(rel, body string) {
		edit := func(root string) { write(root, rel, body) }
		want := built(edit)
		root := newSite()
		dev(root)

		edit(root)
		Eventually(func() map[string]string { return output(root) }, 10*time.Second, 200*time.Millisecond).Should(Equal(want))
	},
		Entry("after an edit to a page in the root language", "content/en/about.md", page("About", "", "Edited")),
		Entry("after an edit to a page in another language", "content/fr/about.md", page("About", "", "Edited")),
		Entry("after an edit to a page with a _data.yaml permalink", "content/fr/blog/post.md", page("Post", "date: 2026-01-02\n", "Edited")),
		Entry("after a new title, which other pages list", "content/en/blog/post.md", page("New Title", "date: 2026-01-02\n", "Post")),
		Entry("after an edit to the layout", "layouts/default.liquid", layout+"<p>Edited</p>\n"),
	)
})
