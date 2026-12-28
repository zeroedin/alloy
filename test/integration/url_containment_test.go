package integration_test

import (
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// ── A URL that leaves the output directory (issue #1773) ────────────────
// permalink: /../out/ wrote the page to out/index.html, next to _site, and
// the build passed. An alias could replace a file of the project. Alloy may
// not write outside the output directory (issue #1254), so a URL that leaves
// it now stops the build. One that stays inside is cleaned up.
//
// See PLAN.md → "A URL stays in the output directory (issue #1773)".

var _ = Describe("A URL that leaves the output directory (issue #1773)", func() {
	var binary, top, root string

	// The project is a few folders down, so what leaves it still ends up in
	// the spec's own folder.
	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
		top = GinkgoT().TempDir()
		root = filepath.Join(top, "a", "b", "site")
	})

	write := func(rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}
	output := func(rel string) string {
		b, _ := os.ReadFile(filepath.Join(root, "_site", rel))
		return string(b)
	}
	build := func(args ...string) (string, error) {
		cmd := exec.Command(binary, append([]string{"build"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	// outside lists every file that isn't in _site or .alloy.
	outside := func() []string {
		GinkgoHelper()
		var files []string
		Expect(filepath.WalkDir(top, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (path == filepath.Join(root, "_site") || path == filepath.Join(root, ".alloy")) {
				return filepath.SkipDir
			}
			if !d.IsDir() {
				files = append(files, path)
			}
			return nil
		})).To(Succeed())
		return files
	}

	site := func(config string) {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n"+config)
		write("layouts/default.liquid", "<html><body>[{{ page.url }}]{{ content }}</body></html>")
	}

	const (
		page    = "---\ntitle: A\nlayout: default\n"
		message = "outside the output directory"
	)

	DescribeTable("stops the build before it writes anything, and names the URL",
		func(config, file, frontMatter, shown string, more ...string) { // more has other files: a path, then what's in it
			site(config)
			write(file, page+frontMatter+"---\nx\n")
			for i := 0; i+1 < len(more); i += 2 {
				write(more[i], more[i+1])
			}
			write("_site/last.txt", "the last build")
			before := outside()

			out, err := build()
			Expect(outside()).To(Equal(before), "nothing may be written outside _site")
			Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
			Expect(out).To(And(ContainSubstring(message), ContainSubstring(shown)))
			Expect(output("last.txt")).To(Equal("the last build"), "the last output stays as it was")
			if config == "" && shown != "added/a.md" {
				Expect(out).To(ContainSubstring(file), "the error names the page")
			}
		},
		Entry("a permalink", "", "content/a.md", "permalink: /../out/\n", "/../out/"),
		Entry("a permalink with a folder first", "", "content/a.md", "permalink: /x/../../out/\n", "/x/../../out/"),
		Entry("a slug in a pattern from _data.yaml", "", "content/blog/a.md", "slug: ../../out\n", "/blog/../../out/",
			"content/blog/_data.yaml", "permalink: /blog/:slug/\n"),
		Entry("a template", "", "content/a.md", "permalink: \"/{{ page.to }}/\"\nto: ../out\n", "/../out/"),
		Entry("a template for each item", "", "content/a.md",
			"pagination:\n  data: site.data.items\n  perPage: 1\n  as: item\npermalink: \"/{{ item.to }}/\"\n", "/../out/",
			"data/items.yaml", "- to: fine\n- to: ../out\n"),
		Entry("an alias", "", "content/a.md", "aliases: [/../out/]\n", "/../out/"),
		Entry("an alias without a slash first", "", "content/a.md", "aliases: [../out/]\n", "../out/"),
		Entry("an alias that is a file of the project", "", "content/a.md", "aliases: [/../plugins/new.js]\n", "/../plugins/new.js"),
		Entry("a page that a plugin adds", "", "content/other.md", "", "added/a.md",
			"plugins/add.js", `export default function (alloy) {
  alloy.hook("onPagesReady", { pages: true }, (payload) => ({
    ...payload,
    pages: [...payload.pages, { path: "added/a.md", url: "/../out/", html: "x", frontMatter: { layout: "default" } }],
  }));
}
`),
		Entry("the word in pagination's URLs", "pagination:\n  path: ../../out\n", "content/a.md",
			"pagination:\n  data: site.data.items\n  perPage: 1\n", "../../out",
			"data/items.yaml", "- one\n- two\n"),
		Entry("a taxonomy's name", "taxonomies:\n  ../out:\n    layout: default\n", "content/a.md", "tags: [a]\n", "../out"),
		Entry("a taxonomy's permalink", "taxonomies:\n  tags:\n    layout: default\n    permalink: /../out/:slug/\n",
			"content/a.md", "tags: [a]\n", "/../out/"),
		Entry("a permalink on a site with languages", "languages: {en: {}, fr: {}}\n",
			"content/fr/a.md", "permalink: /../../out/\n", "/../../out/"),
	)

	It("cleans up a URL that stays inside", func() {
		site("")
		write("content/index.md", page+"---\n[About](/about/) [Old](/old/)\n")
		write("content/a.md", page+"permalink: /x/../about/\naliases: [/./old/]\n---\nx\n")

		out, err := build("--fail-on-broken-links")
		Expect(err).NotTo(HaveOccurred(), "links to both work:\n%s", out)
		Expect(output("about/index.html")).To(ContainSubstring("[/about/]"))
		Expect(output("old/index.html")).To(ContainSubstring("[/about/]"))
		Expect(output("sitemap.xml")).To(ContainSubstring("<loc>http://localhost/about/</loc>"))
	})

	It("finds a conflict with another page at the cleaned URL", func() {
		site("")
		write("content/about.md", page+"---\nx\n")
		write("content/a.md", page+"permalink: /x/../about/\n---\nx\n")

		out, err := build()
		Expect(err).To(HaveOccurred(), "two pages are at /about/:\n%s", out)
		Expect(out).To(And(ContainSubstring("content/about.md"), ContainSubstring("content/a.md")))
	})

	// Guard: only a part that is .. itself goes up.
	It("still builds a URL with dots in its names", func() {
		site("")
		write("content/a.md", page+"permalink: /v1..v2/...more/\n---\nx\n")
		out, err := build()
		Expect(err).NotTo(HaveOccurred(), out)
		Expect(output("v1..v2/...more/index.html")).To(ContainSubstring("[/v1..v2/...more/]"))
	})

	It("shows the error in alloy dev, and writes nothing outside", func() {
		site("")
		write("content/index.md", page+"---\nhome\n")
		write("content/a.md", page+"---\nx\n")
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
		home := func() string {
			resp, err := http.Get(fmt.Sprintf("http://localhost:%d/", port))
			if err != nil {
				return ""
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			return string(b)
		}
		// The watcher starts after "Serving at".
		n := 0
		Eventually(func() string {
			n++
			write("content/a.md", page+fmt.Sprintf("---\nready %d\n", n))
			time.Sleep(200 * time.Millisecond)
			return output("a/index.html")
		}, 15*time.Second, 200*time.Millisecond).Should(ContainSubstring("ready"))
		before := outside()

		for _, line := range []string{"permalink: /../out/\n", "aliases: [/../out/]\n"} {
			write("content/a.md", page+line+"---\nx\n")
			Eventually(home, 10*time.Second, 100*time.Millisecond).Should(ContainSubstring(message))
			Expect(outside()).To(Equal(before), "nothing may be written outside _site")

			write("content/a.md", page+"---\nx\n")
			Eventually(home, 10*time.Second, 100*time.Millisecond).ShouldNot(ContainSubstring(message))
		}
	})
})
