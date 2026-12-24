package integration_test

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// ── .alloy/page-manifest.json lists each page with its URL and source (issue #1557) ──
// After each build, and each rebuild in alloy dev, Alloy writes
// .alloy/page-manifest.json: every page that build made, with its final URL
// and the source file it came from, sorted by URL. Tools read it to open a
// page's source from its URL, or a page's URL from its file, without
// repeating Alloy's permalink rules.
//
//	{"version": 1, "pages": [{"url": "/team/ann/", "source": "content/team.md"}, ...]}
//
//   - source is always the file to edit, from the project root with
//     forward slashes: the content file; for a taxonomy page, the layout
//     that renders it; for a page a plugin added, the plugin's file
//   - aliases and outputs (the page's other formats) appear when there are any
//   - lang appears on multilingual sites
//   - a page with permalink: false makes no page, so it isn't listed
//
// The file is never copied to the output, and a failed build leaves the last
// good one in place.
//
// See PLAN.md → ".alloy/page-manifest.json (issue #1557)".

type manifestPage struct {
	URL     string   `json:"url"`
	Source  string   `json:"source"`
	Aliases []string `json:"aliases"`
	Outputs []string `json:"outputs"`
	Lang    string   `json:"lang"`
}

type pageManifest struct {
	Version int            `json:"version"`
	Pages   []manifestPage `json:"pages"`
}

var _ = Describe(".alloy/page-manifest.json lists each page with its URL and source (issue #1557)", func() {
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

	page := func(title, frontMatter string) string {
		return fmt.Sprintf("---\ntitle: %s\nlayout: default\n%s---\n%s\n", title, frontMatter, title)
	}

	// newSite makes a site with a home page and an about page.
	newSite := func(configExtra string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\n"+configExtra)
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", page("Home", ""))
		write(root, "content/about.md", page("About", ""))
		return root
	}

	build := func(root string) (string, error) {
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	manifestPath := func(root string) string { return filepath.Join(root, ".alloy", "page-manifest.json") }

	readManifest := func(root string) pageManifest {
		GinkgoHelper()
		b, err := os.ReadFile(manifestPath(root))
		Expect(err).NotTo(HaveOccurred(), "the build must write .alloy/page-manifest.json")
		var m pageManifest
		Expect(json.Unmarshal(b, &m)).To(Succeed())
		return m
	}

	built := func(root string) pageManifest {
		GinkgoHelper()
		out, err := build(root)
		Expect(err).NotTo(HaveOccurred(), out)
		return readManifest(root)
	}

	byURL := func(m pageManifest, url string) manifestPage {
		GinkgoHelper()
		for _, p := range m.Pages {
			if p.URL == url {
				return p
			}
		}
		Fail(fmt.Sprintf("no page with url %q in %+v", url, m.Pages))
		return manifestPage{}
	}

	sourceOf := func(p manifestPage) string { return p.Source }

	It("lists each page with its URL and source file, sorted by URL", func() {
		root := newSite("")
		write(root, "content/docs/guide/intro.md", page("Intro", ""))
		m := built(root)

		Expect(m.Version).To(Equal(1))
		Expect(m.Pages).To(HaveLen(3))
		Expect(sourceOf(byURL(m, "/"))).To(Equal("content/index.md"))
		Expect(sourceOf(byURL(m, "/about/"))).To(Equal("content/about.md"))
		Expect(sourceOf(byURL(m, "/docs/guide/intro/"))).To(Equal("content/docs/guide/intro.md"),
			"the path from the project root, with forward slashes")
		urls := []string{}
		for _, p := range m.Pages {
			urls = append(urls, p.URL)
		}
		Expect(sort.StringsAreSorted(urls)).To(BeTrue(), "pages are sorted by URL: %v", urls)
	})

	It("gives a template permalink's URL as Alloy rendered it", func() {
		root := newSite("")
		write(root, "content/tpl.md", page("Hello World", "permalink: \"/x/{{ page.title | slugify }}/\"\n"))
		m := built(root)

		Expect(sourceOf(byURL(m, "/x/hello-world/"))).To(Equal("content/tpl.md"))
	})

	It("lists every page pagination makes from one file", func() {
		root := newSite("")
		write(root, "data/team.yaml", "- ann\n- bo\n- cy\n")
		write(root, "content/team.md", page("Team", "pagination:\n  data: site.data.team\n  perPage: 1\n  as: member\n"))
		out, err := build(root)
		Expect(err).NotTo(HaveOccurred(), out)
		m := readManifest(root)

		var fromTeam []string
		for _, p := range m.Pages {
			if sourceOf(p) == "content/team.md" {
				fromTeam = append(fromTeam, p.URL)
			}
		}
		Expect(fromTeam).To(HaveLen(3), "one entry per page")
		for _, u := range fromTeam {
			Expect(filepath.Join(root, "_site", filepath.FromSlash(u), "index.html")).To(BeAnExistingFile(),
				"each listed URL is a page the build wrote")
		}
	})

	It("lists aliases and other formats with their page", func() {
		root := newSite("")
		write(root, "layouts/default.json.liquid", `{"title": {{ page.title | json }}}`)
		write(root, "content/post.md", page("Post", "aliases: [\"/old/\"]\noutputs: [\"html\", \"json\"]\n"))
		m := built(root)

		p := byURL(m, "/post/")
		Expect(p.Aliases).To(Equal([]string{"/old/"}))
		Expect(p.Outputs).To(HaveLen(1))
		Expect(p.Outputs[0]).To(HavePrefix("/post/"))
		Expect(p.Outputs[0]).To(HaveSuffix(".json"))
		Expect(byURL(m, "/about/").Aliases).To(BeNil(), "aliases is left out when a page has none")
	})

	It("gives the layout for taxonomy pages and the plugin for a page a plugin added", func() {
		root := newSite("taxonomies:\n  tags:\n")
		write(root, "layouts/tags.liquid", "Tags")
		write(root, "content/about.md", page("About", "tags: [\"news\"]\n"))
		write(root, "plugins/inject.js", `export default function(alloy) {
  alloy.hook('onPagesReady', { pages: true, pageFields: ["*"] }, function(payload) {
    payload.pages.push({ path: 'demos/button.md', url: '/demos/button/', frontMatter: { title: 'Button', layout: 'default' }, content: 'Button' });
    return payload;
  });
}`)
		m := built(root)

		Expect(sourceOf(byURL(m, "/demos/button/"))).To(Equal("plugins/inject.js"),
			"the plugin that added the page is the file to edit")
		Expect(sourceOf(byURL(m, "/tags/"))).To(Equal("layouts/tags.liquid"),
			"no content file makes the taxonomy's page: its layout does")
		Expect(sourceOf(byURL(m, "/tags/news/"))).To(Equal("layouts/tags.liquid"),
			"a taxonomy renders its term pages with the same layout")
		for _, p := range m.Pages {
			Expect(p.Source).NotTo(BeEmpty(), "every page has a file to edit: %+v", p)
		}
	})

	It("leaves out a page with permalink: false", func() {
		root := newSite("")
		write(root, "content/notes.md", page("Notes", "permalink: false\n"))
		m := built(root)

		for _, p := range m.Pages {
			Expect(sourceOf(p)).NotTo(Equal("content/notes.md"), "the page makes no output, so the build made no page")
			Expect(p.URL).NotTo(BeEmpty())
		}
	})

	It("gives each page's language on a multilingual site", func() {
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\nlanguages:\n  en:\n    weight: 1\n    root: true\n  fr:\n    weight: 2\n")
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/en/about.md", page("About", ""))
		write(root, "content/fr/about.md", page("À propos", ""))
		m := built(root)

		Expect(byURL(m, "/about/").Lang).To(Equal("en"))
		Expect(byURL(m, "/fr/about/").Lang).To(Equal("fr"))
	})

	It("writes the same file for the same site", func() {
		root := newSite("")
		for _, n := range []string{"c", "a", "b"} {
			write(root, "content/"+n+".md", page(n, ""))
		}
		_ = built(root)
		first, err := os.ReadFile(manifestPath(root))
		Expect(err).NotTo(HaveOccurred())
		_ = built(root)
		second, err := os.ReadFile(manifestPath(root))
		Expect(err).NotTo(HaveOccurred())

		Expect(string(second)).To(Equal(string(first)))
	})

	It("never copies the file to the output", func() {
		root := newSite("")
		_ = built(root)

		Expect(filepath.Join(root, "_site", "page-manifest.json")).NotTo(BeAnExistingFile())
		Expect(filepath.Join(root, "_site", ".alloy")).NotTo(BeADirectory())
	})

	It("keeps the last good file when a build fails", func() {
		root := newSite("")
		_ = built(root)
		good, err := os.ReadFile(manifestPath(root))
		Expect(err).NotTo(HaveOccurred())

		write(root, "content/about.md", "---\ntitle: About\nlayout: nonexistent\n---\nAbout\n")
		out, err := build(root)
		Expect(err).To(HaveOccurred(), out)

		after, err := os.ReadFile(manifestPath(root))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(after)).To(Equal(string(good)))
	})

	Context("in alloy dev", func() {
		dev := func(root string) *gbytes.Buffer {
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
			return out
		}

		urls := func(root string) []string {
			b, err := os.ReadFile(manifestPath(root))
			if err != nil {
				return nil
			}
			var m pageManifest
			if json.Unmarshal(b, &m) != nil {
				return nil
			}
			var us []string
			for _, p := range m.Pages {
				us = append(us, p.URL)
			}
			return us
		}

		It("lists drafts, and keeps the list current after each rebuild", func() {
			root := newSite("")
			write(root, "content/plan.md", page("Plan", "draft: true\n"))
			dev(root)

			Eventually(func() []string { return urls(root) }, 15*time.Second).Should(
				ContainElements("/", "/about/", "/plan/"), "alloy dev builds drafts, so they're listed")

			write(root, "content/news.md", page("News", ""))
			Eventually(func() []string { return urls(root) }, 15*time.Second, 250*time.Millisecond).Should(
				ContainElement("/news/"), "a page added while alloy dev runs is listed after the rebuild")

			Expect(os.Remove(filepath.Join(root, "content", "about.md"))).To(Succeed())
			Eventually(func() []string { return urls(root) }, 15*time.Second, 250*time.Millisecond).ShouldNot(
				ContainElement("/about/"), "a deleted page leaves the list")
			Expect(urls(root)).To(ContainElements("/", "/plan/", "/news/"),
				"an incremental rebuild keeps the pages it didn't render again")
		})
	})

	It("doesn't list drafts in alloy build", func() {
		root := newSite("")
		write(root, "content/plan.md", page("Plan", "draft: true\n"))
		m := built(root)

		for _, p := range m.Pages {
			Expect(p.URL).NotTo(Equal("/plan/"))
		}
	})
})
