package integration_test

import (
	"encoding/json"
	"fmt"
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

// ── Warn about internal links that go nowhere (issue #1561) ─────────────
// Every alloy build and every alloy dev rebuild checks the links in the
// finished pages: <a href>, <img src> and srcset, <source>, <link href> and
// <script src>. A link within the site to something the build didn't make is
// a warning. Links to other sites aren't checked.
//
//   - Every kind of output is a valid target: pages, aliases, taxonomy and
//     paginated pages, other formats, and files from static/ and assets/.
//   - Links resolve as a browser would: relative links, with or without a
//     trailing slash, ?query and #fragment ignored, %-encoding decoded. With
//     a baseURL path such as /docs, a site link starts with it.
//   - The terminal shows one warning per broken target, with how many pages
//     link to it. A target that's a draft says so.
//   - links.ignore lists paths the host serves itself.
//   - --fail-on-broken-links, or links.failOnBroken: true, fails the build.
//   - .alloy/build-errors.json (issue #1542) lists each broken link under
//     warnings, and .alloy/page-manifest.json (issue #1557) gives each page
//     linkedFrom: the URLs of the pages that link to it.
//
// See PLAN.md → "Broken internal links (issue #1561)".

type linkWarning struct {
	Stage  string `json:"stage"`
	Page   string `json:"page"`
	URL    string `json:"url"`
	Link   string `json:"link"`
	Target string `json:"target"`
	Draft  bool   `json:"draft"`
}

var _ = Describe("Warn about internal links that go nowhere (issue #1561)", func() {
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

	page := func(title, frontMatter, body string) string {
		return fmt.Sprintf("---\ntitle: %s\nlayout: default\n%s---\n%s\n", title, frontMatter, body)
	}

	newSite := func(configExtra string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: https://example.com\n"+configExtra)
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", page("Home", "", "Home"))
		write(root, "content/about.md", page("About", "", "About"))
		return root
	}

	build := func(root string, args ...string) (string, error) {
		cmd := exec.Command(binary, append([]string{"build"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	passed := func(root string, args ...string) string {
		GinkgoHelper()
		out, err := build(root, args...)
		Expect(err).NotTo(HaveOccurred(), "a broken link is a warning, so the build passes:\n%s", out)
		return out
	}

	warnings := func(root string) []linkWarning {
		GinkgoHelper()
		b, err := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
		Expect(err).NotTo(HaveOccurred(), "issue #1542 writes .alloy/build-errors.json")
		var report struct {
			Warnings []linkWarning `json:"warnings"`
		}
		Expect(json.Unmarshal(b, &report)).To(Succeed())
		return report.Warnings
	}

	targets := func(ws []linkWarning) []string {
		var ts []string
		for _, w := range ws {
			ts = append(ts, w.Target)
		}
		return ts
	}

	It("warns about a link to a page that doesn't exist, and the build still passes", func() {
		root := newSite("")
		write(root, "content/about.md", page("About", "", `See the [open day](/blog/spring/) and [team](/team/).`))
		out := passed(root)

		Expect(out).To(MatchRegexp(`(?i)warning: broken link to /blog/spring/`))
		Expect(out).To(MatchRegexp(`(?i)warning: broken link to /team/`))
		Expect(out).To(ContainSubstring("content/about.md"))
		Expect(warnings(root)).To(ConsistOf(
			linkWarning{Stage: "links", Page: "content/about.md", URL: "/about/", Link: "/blog/spring/", Target: "/blog/spring/"},
			linkWarning{Stage: "links", Page: "content/about.md", URL: "/about/", Link: "/team/", Target: "/team/"},
		))
		Expect(filepath.Join(root, "_site", "about", "index.html")).To(BeAnExistingFile(), "the site is written")
	})

	It("checks images, srcset, <source>, <link> and <script>", func() {
		root := newSite("")
		write(root, "static/ok.png", "png")
		write(root, "content/about.md", page("About", "",
			`<img src="/img/gone.png" srcset="/ok.png 1x, /img/gone2x.png 2x">`+"\n"+
				`<picture><source srcset="/img/gone.webp"></picture>`+"\n"+
				`<link rel="stylesheet" href="/css/gone.css"><script src="/js/gone.js"></script>`))
		passed(root)

		Expect(targets(warnings(root))).To(ConsistOf("/img/gone.png", "/img/gone2x.png", "/img/gone.webp", "/css/gone.css", "/js/gone.js"))
	})

	It("accepts every kind of output as a target", func() {
		root := newSite("taxonomies:\n  tags:\n")
		write(root, "layouts/tags.liquid", "Tags")
		write(root, "layouts/term.liquid", "Term")
		write(root, "layouts/default.json.liquid", `{"t": {{ page.title | json }}}`)
		write(root, "static/img/logo.png", "png")
		write(root, "assets/css/site.css", "body{}")
		write(root, "data/team.yaml", "- ann\n- bo\n")
		write(root, "content/team.md", page("Team", "pagination:\n  data: site.data.team\n  perPage: 1\n  as: member\n", "Team"))
		write(root, "content/post.md", page("Post", "aliases: [\"/old/\"]\noutputs: [\"html\", \"json\"]\ntags: [\"news\"]\n", "Post"))
		write(root, "content/index.md", page("Home", "", strings.Join([]string{
			`<a href="/about/">a</a>`, `<a href="/about">no slash</a>`, `<a href="about/">relative</a>`,
			`<a href="/about/?x=1#top">query and fragment</a>`, `<a href="#top">fragment only</a>`,
			`<a href="/old/">alias</a>`, `<a href="/tags/">tags</a>`, `<a href="/tags/news/">term</a>`,
			`<a href="/team/page/2/">paginated</a>`, `<a href="/post/index.json">json</a>`,
			`<a href="/img/logo.png">static</a>`, `<a href="/css/site.css">asset</a>`,
			`<a href="https://example.com/about/">own baseURL</a>`,
			`<a href="https://other.example/missing/">other site</a>`, `<a href="mailto:a@example.com">mail</a>`,
		}, "\n")))
		write(root, "content/café.md", page("Café", "", `<a href="../about/">up</a> <a href="/caf%C3%A9/">self</a>`))
		passed(root)

		Expect(warnings(root)).To(BeEmpty(), "every link above points at something the build made, or outside the site")
	})

	It("checks full links to the site's own baseURL", func() {
		root := newSite("")
		write(root, "content/about.md", page("About", "", `<a href="https://example.com/nope/">x</a>`))
		passed(root)

		Expect(targets(warnings(root))).To(ConsistOf("/nope/"))
	})

	It("expects site links to start with a baseURL's path", func() {
		root := newSite("")
		write(root, "alloy.config.yaml", "title: X\nbaseURL: https://example.com/docs\n")
		write(root, "layouts/default.liquid", `<html><body><a href="{{ "/about/" | url }}">ok</a>{{ content }}</body></html>`)
		write(root, "content/index.md", page("Home", "", `<a href="/docs/nope/">broken</a> <a href="/elsewhere/">another app on the host</a>`))
		passed(root)

		ws := warnings(root)
		Expect(targets(ws)).To(ConsistOf("/nope/"), "/docs/about/ is the about page; /elsewhere/ is outside the site")
		Expect(ws[0].Link).To(Equal("/docs/nope/"), "the link as written")
	})

	It("gives one terminal warning per target, with how many pages link to it", func() {
		root := newSite("")
		write(root, "layouts/default.liquid", `<html><body><nav><a href="/team/">Team</a></nav>{{ content }}</body></html>`)
		out := passed(root)

		Expect(strings.Count(strings.ToLower(out), "broken link to /team/")).To(Equal(1), out)
		Expect(out).To(ContainSubstring("2 pages"))
		Expect(warnings(root)).To(HaveLen(2), "the file lists each link, so a tool can show it on each page")
	})

	It("says when the target is a draft", func() {
		root := newSite("")
		write(root, "content/plan.md", page("Plan", "draft: true\n", "Plan"))
		write(root, "content/about.md", page("About", "", `<a href="/plan/">plan</a>`))
		out := passed(root)

		Expect(out).To(MatchRegexp(`(?i)broken link to /plan/.*draft`))
		Expect(warnings(root)).To(ConsistOf(linkWarning{Stage: "links", Page: "content/about.md", URL: "/about/", Link: "/plan/", Target: "/plan/", Draft: true}))
	})

	It("skips the paths in links.ignore", func() {
		root := newSite("links:\n  ignore: [\"/api/\", \"/media/\"]\n")
		write(root, "content/about.md", page("About", "", `<a href="/api/v1/users">api</a> <img src="/media/a.jpg"> <a href="/nope/">x</a>`))
		passed(root)

		Expect(targets(warnings(root))).To(ConsistOf("/nope/"))
	})

	It("fails the build with --fail-on-broken-links", func() {
		root := newSite("")
		write(root, "content/about.md", page("About", "", `<a href="/team/">team</a>`))
		out, err := build(root, "--fail-on-broken-links")

		Expect(err).To(HaveOccurred())
		Expect(out).To(ContainSubstring("/team/"))
	})

	It("fails the build with links.failOnBroken: true", func() {
		root := newSite("links:\n  failOnBroken: true\n")
		write(root, "content/about.md", page("About", "", `<a href="/team/">team</a>`))
		out, err := build(root)

		Expect(err).To(HaveOccurred())
		Expect(out).To(ContainSubstring("/team/"))
	})

	It("gives each page linkedFrom in the page manifest", func() {
		root := newSite("")
		write(root, "content/index.md", page("Home", "", `<a href="/about/">about</a>`))
		write(root, "content/news.md", page("News", "", `<a href="/about">about</a> <a href="/about/#x">again</a>`))
		passed(root)

		b, err := os.ReadFile(filepath.Join(root, ".alloy", "page-manifest.json"))
		Expect(err).NotTo(HaveOccurred(), "issue #1557 writes .alloy/page-manifest.json")
		var m struct {
			Pages []struct {
				URL        string   `json:"url"`
				LinkedFrom []string `json:"linkedFrom"`
			} `json:"pages"`
		}
		Expect(json.Unmarshal(b, &m)).To(Succeed())
		for _, p := range m.Pages {
			if p.URL == "/about/" {
				Expect(p.LinkedFrom).To(Equal([]string{"/", "/news/"}), "each linking page once, sorted")
				return
			}
		}
		Fail("/about/ isn't in the page manifest")
	})

	It("warns in alloy dev when a page others link to is deleted", func() {
		root := newSite("")
		write(root, "content/spring.md", page("Spring", "", "Spring"))
		write(root, "content/about.md", page("About", "", `<a href="/spring/">open day</a>`))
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
		// alloy dev says so before it watches the files.
		n := 0
		Eventually(func() string {
			n++
			write(root, "content/index.md", page("Home", "", fmt.Sprint("Home ", n)))
			return string(out.Contents())
		}, 15*time.Second, 250*time.Millisecond).Should(ContainSubstring("rebuild complete"))
		Expect(strings.ToLower(string(out.Contents()))).NotTo(ContainSubstring("broken link"))

		Expect(os.Remove(filepath.Join(root, "content", "spring.md"))).To(Succeed())
		Eventually(func() string { return strings.ToLower(string(out.Contents())) }, 15*time.Second, 250*time.Millisecond).Should(
			ContainSubstring("broken link to /spring/"),
			"the rebuild didn't render about.md again, but its link now goes nowhere")
	})

	// Guard: a link to a draft works in alloy dev, which builds drafts.
	It("doesn't warn about a draft in alloy dev", func() {
		root := newSite("")
		write(root, "content/plan.md", page("Plan", "draft: true\n", "Plan"))
		write(root, "content/about.md", page("About", "", `<a href="/plan/">plan</a>`))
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
		Consistently(func() string { return strings.ToLower(string(out.Contents())) }, 2*time.Second).ShouldNot(ContainSubstring("broken link"))
	})
})
