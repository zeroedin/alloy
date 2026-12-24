package integration_test

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// ── alloy dev --datetime previews the site at a given moment (issue #1554) ──
// A page with a future publishDate or a past expiryDate is left out of
// alloy dev, so its author can't see it. --datetime filters pages against
// the given moment instead of the current time. Collections follow, drafts
// work as they do now, "now" in templates is the given moment, and the time
// stays fixed while alloy dev runs. Values without an offset are read in the
// site's time zone (issue #1553).
//
// See PLAN.md → "alloy dev --datetime (issue #1554)".

var _ = Describe("alloy dev --datetime previews the site at a given moment (issue #1554)", func() {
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

	// newSite makes a site with a home page that prints "now" and lists the
	// blog collection, a blog post that publishes in 2099, a page that
	// expires in mid-2020, and two pages that swap at /notice/ on
	// 2099-03-01.
	newSite := func(configExtra string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\n"+configExtra)
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", page("Home", "",
			`<p id="now">{{ "now" | date: "%Y-%m-%d %H:%M" }}</p>`+"\n"+
				`<p id="blog">{% for p in collections.blog %}{{ p.title }};{% endfor %}</p>`))
		write(root, "content/blog/_data.yaml", "permalink: \"/blog/:year/:slug/\"\n")
		write(root, "content/blog/launch.md", page("Launch", "date: 2099-03-01\npublishDate: 2099-03-01\n", "Launch"))
		write(root, "content/blog/hello.md", page("Hello", "date: 2020-01-01\n", "Hello"))
		write(root, "content/promo.md", page("Promo", "expiryDate: 2020-06-01\n", "Promo"))
		write(root, "content/old-notice.md", page("Old", "permalink: /notice/\nexpiryDate: 2099-03-01\n", "Old notice"))
		write(root, "content/new-notice.md", page("New", "permalink: /notice/\npublishDate: 2099-03-01\n", "New notice"))
		return root
	}

	freePort := func() int {
		GinkgoHelper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		defer ln.Close()
		return ln.Addr().(*net.TCPAddr).Port
	}

	type running struct {
		base string
		out  *gbytes.Buffer
	}

	// dev runs alloy dev in root with args until it serves.
	dev := func(root string, args ...string) running {
		GinkgoHelper()
		out := gbytes.NewBuffer()
		cmd := exec.Command(binary, append([]string{"dev", "--port", fmt.Sprint(freePort())}, args...)...)
		cmd.Dir = root
		session, err := gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`),
			"alloy dev %s must start:\n%s", strings.Join(args, " "), out.Contents())
		port := regexp.MustCompile(`Serving at http://localhost:(\d+)`).FindSubmatch(out.Contents())[1]
		return running{base: "http://localhost:" + string(port), out: out}
	}

	get := func(r running, path string) (int, string) {
		GinkgoHelper()
		resp, err := http.Get(r.base + path)
		Expect(err).NotTo(HaveOccurred())
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		Expect(err).NotTo(HaveOccurred())
		return resp.StatusCode, string(body)
	}

	It("shows a page whose publishDate has arrived at the given moment", func() {
		r := dev(newSite(""), "--datetime", "2099-03-01")

		status, body := get(r, "/blog/2099/launch/")
		Expect(status).To(Equal(http.StatusOK), "the page publishes on 2099-03-01")
		Expect(body).To(ContainSubstring("Launch"))
	})

	It("shows a page whose expiryDate hasn't passed at the given moment", func() {
		r := dev(newSite(""), "--datetime", "2020-01-01")

		status, _ := get(r, "/promo/")
		Expect(status).To(Equal(http.StatusOK), "the page expires on 2020-06-01")
	})

	It("lists the pages live at that moment in collections", func() {
		r := dev(newSite(""), "--datetime", "2099-03-01")

		_, body := get(r, "/")
		Expect(body).To(ContainSubstring(`<p id="blog">Launch;Hello;</p>`))
	})

	It("shows the new page when two pages swap at that moment", func() {
		r := dev(newSite(""), "--datetime", "2099-03-01")

		status, body := get(r, "/notice/")
		Expect(status).To(Equal(http.StatusOK))
		Expect(body).To(ContainSubstring("New notice"),
			"the old page is expired from its expiryDate onward, so the two don't conflict")
	})

	It("shows the old page just before the swap", func() {
		r := dev(newSite(""), "--datetime", "2099-02-28 23:59:59")

		_, body := get(r, "/notice/")
		Expect(body).To(ContainSubstring("Old notice"))
	})

	It(`gives templates the given moment as "now"`, func() {
		r := dev(newSite(""), "--datetime", "2099-03-01T09:30:00-07:00")

		_, body := get(r, "/")
		Expect(body).To(ContainSubstring(`<p id="now">2099-03-01 16:30</p>`),
			"09:30 at -07:00 is 16:30 UTC, and a site without a timezone shows UTC")
	})

	It("says which moment it's showing", func() {
		r := dev(newSite(""), "--datetime", "2099-03-01")

		Expect(string(r.out.Contents())).To(ContainSubstring("Showing the site as of 2099-03-01T00:00:00Z"))
	})

	It("keeps the moment fixed across rebuilds", func() {
		root := newSite("")
		r := dev(root, "--datetime", "2099-03-01")
		_, before := get(r, "/")
		Expect(before).To(ContainSubstring(`<p id="now">2099-03-01 00:00</p>`))

		// "Serving at" prints before the watcher has registered its folders,
		// so a write right after it can be missed. Rewrite the page as it is
		// until the watcher reports it, then edit it.
		launch := func(body string) {
			write(root, "content/blog/launch.md", page("Launch", "date: 2099-03-01\npublishDate: 2099-03-01\n", body))
		}
		Eventually(func() bool {
			launch("Launch")
			return strings.Contains(string(r.out.Contents()), "rebuilding")
		}, 15*time.Second, 250*time.Millisecond).Should(BeTrue(),
			"the watcher must report a change before the test edits the page")

		launch("Launch, edited")
		Eventually(func() string { _, b := get(r, "/blog/2099/launch/"); return b }, 15*time.Second, 250*time.Millisecond).Should(
			ContainSubstring("Launch, edited"), "a rebuild must still show the page that publishes on 2099-03-01")
		_, after := get(r, "/")
		Expect(after).To(ContainSubstring(`<p id="now">2099-03-01 00:00</p>`), `"now" doesn't move on`)
	})

	It("reads a value without an offset in the site's time zone (issue #1553)", func() {
		root := newSite("timezone: Pacific/Honolulu\n")
		write(root, "content/talk.md", page("Talk", "publishDate: 2099-03-01T17:00:00Z\n", "Talk"))
		r := dev(root, "--datetime", "2099-03-01 08:00:00")

		status, _ := get(r, "/talk/")
		Expect(status).To(Equal(http.StatusOK),
			"08:00 in Honolulu is 18:00 UTC, after the talk publishes at 17:00 UTC")
	})

	It("stops with an error that names the value and lists the formats", func() {
		cmd := exec.Command(binary, "dev", "--port", fmt.Sprint(freePort()), "--datetime", "tomorrow")
		cmd.Dir = newSite("")
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Expect(err).NotTo(HaveOccurred())

		Eventually(session, 30*time.Second).Should(gexec.Exit(1))
		out := string(session.Out.Contents()) + string(session.Err.Contents())
		Expect(out).To(ContainSubstring("--datetime"))
		Expect(out).To(ContainSubstring("tomorrow"))
		Expect(out).To(ContainSubstring("2027-03-01"))
		Expect(out).To(ContainSubstring("2027-03-01 09:00:00"))
		Expect(out).To(ContainSubstring("2027-03-01T09:00:00-07:00"))
	})

	// Guards: without the option nothing changes, and drafts work as now.
	It("hides future and expired pages without the option", func() {
		r := dev(newSite(""))

		status, _ := get(r, "/blog/2099/launch/")
		Expect(status).To(Equal(http.StatusNotFound))
		status, _ = get(r, "/promo/")
		Expect(status).To(Equal(http.StatusNotFound))
	})

	It("still shows a draft whatever its dates", func() {
		root := newSite("")
		write(root, "content/plan.md", page("Plan", "draft: true\npublishDate: 2199-01-01\n", "Plan"))
		r := dev(root, "--datetime", "2099-03-01")

		status, _ := get(r, "/plan/")
		Expect(status).To(Equal(http.StatusOK), "alloy dev shows drafts, whatever their dates")
	})
})
