package integration_test

import (
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// ── alloy dev renders only what an edit needs, with languages (issue #1823) ──
// On a site with languages, every rebuild in alloy dev was a full one. A
// plugin that server-renders components runs on each page that a rebuild
// renders, so one edit ran it on the whole site.
//
// Here a plugin stamps every page it gets, so a page whose stamp is new was
// rendered. Without the stamps, the site must be what alloy build makes from
// the same files.
//
// See PLAN.md → "Rebuilds on a multilingual site (issues #1625, #1823)".

var _ = Describe("alloy dev renders only what an edit needs, with languages (issue #1823)", func() {
	var (
		binary  string
		source  *httptest.Server
		fetches atomic.Int32
	)

	BeforeEach(func() {
		binary = buildAlloy()
		fetches.Store(0)
		source = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fetches.Add(1)
			fmt.Fprint(w, `{"text": "from the source"}`)
		}))
		DeferCleanup(source.Close)
	})

	const (
		lists  = "collections:\n  blog: {}\ntaxonomies:\n  tags: {}\n"
		layout = "<p>[{{ page.url }}] [{{ page.lang }}] [{{ site.language.code }}] {{ page.note }} {{ site.data.remote.text }} {{ content }}</p>\n" +
			"<p>posts: {% for p in collections.blog %}{{ p.url }};{% endfor %}</p>\n" +
			"<p>translations: {% for t in page.translations %}{{ t.lang }} {{ t.url }} {{ t.title }};{% endfor %}</p>\n"
		stampPlugin = `export default function (alloy) {
  alloy.hook("onPageRendered", {}, (page) => {
    page.html += "<!-- stamp " + Date.now() + "-" + Math.random() + " -->";
    return page;
  });
}
`
	)
	stamp := regexp.MustCompile(`<!-- stamp [^>]* -->`)

	write := func(root, rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	page := func(title, extra, body string) string {
		return "---\ntitle: " + title + "\nlayout: default\n" + extra + "---\n" + body + "\n"
	}

	other := func(body string) string {
		return "---\ntitle: Other\nlayout: other\n---\n" + body + "\n"
	}

	newSite := func(config string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\n"+config+
			"sources:\n  remote:\n    type: rest\n    url: "+source.URL+"\n"+
			"languages:\n  en:\n    root: true\n  fr: {}\n")
		write(root, "plugins/stamp.js", stampPlugin)
		write(root, "layouts/default.liquid", layout)
		write(root, "layouts/other.liquid", "<p>{{ page.url }}</p>\n")
		write(root, "layouts/tags.liquid", "<p>{{ page.url }}</p>\n")
		write(root, "data/team.yaml", "- Ana\n- Ben\n- Cleo\n")
		// A page outside the languages' folders isn't part of the site.
		write(root, "content/outside.md", page("Outside", "", "Outside"))
		for _, lang := range []string{"en", "fr"} {
			write(root, "content/"+lang+"/about.md", page("About", "", "About"))
			write(root, "content/"+lang+"/other.md", other("Other"))
			write(root, "content/"+lang+"/blog/_data.yaml", "permalink: \"/news/:slug/\"\nnote: first\n")
			write(root, "content/"+lang+"/blog/post.md", page("Post", "date: 2026-01-02\ntags: [news]\n", "Post"))
			write(root, "content/"+lang+"/blog/second.md", page("Second", "date: 2026-01-03\ntags: [news]\n", "Second"))
			write(root, "content/"+lang+"/team.md", page("Team", "pagination:\n  data: site.data.team\n  perPage: 2\n  as: people\n",
				"{% for p in people %}{{ p }};{% endfor %}"))
		}
		write(root, "content/en/extra.md", page("Extra", "", "Extra"))
		return root
	}

	// read returns every page in root's output, and the page manifest.
	read := func(root string) map[string]string {
		GinkgoHelper()
		files := map[string]string{}
		add := func(path string) {
			rel, err := filepath.Rel(root, path)
			Expect(err).NotTo(HaveOccurred())
			b, _ := os.ReadFile(path) // a rebuild can be writing it
			files[filepath.ToSlash(rel)] = string(b)
		}
		filepath.WalkDir(filepath.Join(root, "_site"), func(path string, d fs.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(path, ".html") {
				add(path)
			}
			return nil
		})
		add(filepath.Join(root, ".alloy", "page-manifest.json"))
		return files
	}

	unstamped := func(files map[string]string) map[string]string {
		out := make(map[string]string, len(files))
		for path, body := range files {
			out[path] = stamp.ReplaceAllString(body, "")
		}
		return out
	}

	// rendered returns the pages in after whose stamp isn't the one in before.
	rendered := func(before, after map[string]string) []string {
		pages := []string{}
		for path, body := range after {
			if strings.HasSuffix(path, ".html") && stamp.FindString(body) != stamp.FindString(before[path]) {
				pages = append(pages, strings.TrimSuffix(strings.TrimPrefix(path, "_site"), "index.html"))
			}
		}
		return pages
	}

	// built is what alloy build makes from the site after edit.
	built := func(config string, edit func(root string)) map[string]string {
		GinkgoHelper()
		root := newSite(config)
		edit(root)
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
		return unstamped(read(root))
	}

	// dev starts alloy dev in root, makes one edit and undoes it, and returns
	// the output. On any site, the first edit after startup also renders the
	// paginated pages, whatever it changed.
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
		for _, text := range []string{"Changed", "Other"} {
			write(root, "content/en/other.md", other(text))
			Eventually(out, 10*time.Second).Should(gbytes.Say("rebuild complete"))
		}
		return out
	}

	DescribeTable("renders these pages, as alloy build makes them", func(config, rel, body string, pages ...string) {
		edit := func(root string) { write(root, rel, body) }
		want := built(config, edit)
		root := newSite(config)
		out := dev(root)
		before := read(root)
		Expect(stamp.FindString(before["_site/about/index.html"])).NotTo(BeEmpty(), "the plugin must stamp the pages")
		fetched := fetches.Load()

		edit(root)
		Eventually(out, 10*time.Second).Should(gbytes.Say("rebuild complete"))
		after := read(root)
		Expect(unstamped(after)).To(Equal(want))
		Expect(rendered(before, after)).To(ConsistOf(pages))
		Expect(fetches.Load()).To(Equal(fetched), "a rebuild must not fetch the sources again")
	},
		Entry("the page, after new text in the root language", lists,
			"content/en/about.md", page("About", "", "Edited"), "/about/"),
		Entry("the page, after new text in another language", lists,
			"content/fr/about.md", page("About", "", "Edited"), "/fr/about/"),
		Entry("the page, after new text in a post that lists and tag pages show", lists,
			"content/fr/blog/post.md", page("Post", "date: 2026-01-02\ntags: [news]\n", "Edited"), "/fr/news/post/"),
		Entry("the pages with the layout, after an edit to it", lists,
			"layouts/other.liquid", "<p>{{ page.url }} edited</p>\n", "/other/", "/fr/other/"),
		Entry("the folder's pages and their translations, after an edit to its _data.yaml", "",
			"content/fr/blog/_data.yaml", "permalink: \"/nouvelles/:slug/\"\nnote: edited\n",
			"/fr/nouvelles/post/", "/fr/nouvelles/second/", "/news/post/", "/news/second/"),
		Entry("the pages that paginate a data file, after an edit to it", lists,
			"data/team.yaml", "- Ana\n- Ben\n- Cleo\n- Dan\n", "/team/", "/team/page/2/", "/fr/team/", "/fr/team/page/2/"),
		Entry("the page and its translation, after a new title", "",
			"content/fr/about.md", page("À propos", "", "About"), "/about/", "/fr/about/"),
		Entry("a new page and its translation", "",
			"content/fr/extra.md", page("Extra", "", "Extra"), "/extra/", "/fr/extra/"),
	)

	It("takes the link to an expired page off its translation, with the next rebuild", func() {
		root := newSite("")
		out := dev(root)
		expires := time.Now().Add(4 * time.Second).UTC().Truncate(time.Second)
		write(root, "content/fr/extra.md", page("Extra", "expiryDate: "+expires.Format(time.RFC3339)+"\n", "Extra"))
		translation := func() string { return read(root)["_site/extra/index.html"] }
		Eventually(translation, 3*time.Second, 50*time.Millisecond).Should(ContainSubstring("/fr/extra/"))
		Eventually(time.Now, 10*time.Second, 100*time.Millisecond).Should(BeTemporally(">", expires))
		Eventually(out, 10*time.Second).Should(gbytes.Say("rebuild complete"))

		write(root, "content/en/other.md", other("Edited"))
		Eventually(out, 10*time.Second).Should(gbytes.Say("rebuild complete"))
		Expect(translation()).NotTo(ContainSubstring("/fr/extra/"))
		Expect(filepath.Join(root, "_site/fr/extra/index.html")).NotTo(BeAnExistingFile())
	})

	It("shows an edit while a data file is broken, as with one language", func() {
		root := newSite(lists)
		out := dev(root)
		write(root, "data/team.yaml", "- [Ana\n")
		Eventually(out, 10*time.Second).Should(gbytes.Say("rebuild (complete|failed)"))

		write(root, "content/fr/about.md", page("About", "", "Edited"))
		Eventually(func() string { return read(root)["_site/fr/about/index.html"] }, 10*time.Second, 200*time.Millisecond).
			Should(ContainSubstring("Edited"))
	})
})
