package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── The site's time zone (issue #1553) ─────────────────────────────────
// A site can set `timezone: <IANA name>`. Every date without an offset is
// then read in that zone, and every date is shown in it:
//   - read: front matter (built-in and custom fields, YAML, TOML or JSON),
//     data files (data/ and _data.yaml), and strings given to the date filter
//   - shown: the date filter, "now", and the :year, :month and :day
//     permalink tokens
//
// A date with an offset keeps its exact moment. Without `timezone`, dates
// are read and shown in UTC, as before. An unknown zone fails the build.
//
// The specs use Pacific/Honolulu: UTC-10 all year, with no daylight saving,
// so the expected values don't move with the season.
//
// See PLAN.md → "The site's time zone (issue #1553)".

var _ = Describe("The site's time zone (issue #1553)", func() {
	const (
		zone     = "timezone: Pacific/Honolulu\n"
		withZone = "%Y-%m-%d %H:%M %z"
	)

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

	// newSite makes a site whose config adds extra (such as the timezone
	// line), with the given content files.
	newSite := func(extra string, files map[string]string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: https://example.com\n"+extra)
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		for rel, body := range files {
			write(root, rel, body)
		}
		return root
	}

	build := func(root string) (string, error) {
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	// built builds root and returns the page at rel in the output.
	built := func(root, rel string) string {
		GinkgoHelper()
		out, err := build(root)
		Expect(err).NotTo(HaveOccurred(), out)
		b, err := os.ReadFile(filepath.Join(root, "_site", rel))
		Expect(err).NotTo(HaveOccurred())
		return string(b)
	}

	// page is a YAML front matter page with the given extra front matter
	// and body.
	page := func(frontMatter, body string) string {
		return "---\ntitle: P\nlayout: default\n" + frontMatter + "---\n" + body + "\n"
	}

	// wallClock is t as a date and time with no offset.
	wallClock := func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05") }

	Context("reading dates", func() {
		It("reads a front matter date without an offset in the site's zone", func() {
			root := newSite(zone, map[string]string{
				"content/index.md": page("date: 2026-05-01 09:00:00\n", `<p id="d">{{ page.date | date: "`+withZone+`" }}</p>`),
			})
			Expect(built(root, "index.html")).To(ContainSubstring(`<p id="d">2026-05-01 09:00 -1000</p>`))
		})

		It("reads a date with no time as midnight in the site's zone", func() {
			root := newSite(zone, map[string]string{
				"content/index.md": page("date: 2026-05-01\n", `<p id="d">{{ page.date | date: "`+withZone+`" }}</p>`),
			})
			Expect(built(root, "index.html")).To(ContainSubstring(`<p id="d">2026-05-01 00:00 -1000</p>`))
		})

		It("keeps the exact moment of a date with an offset", func() {
			root := newSite(zone, map[string]string{
				"content/index.md": page("date: 2026-05-02T05:00:00Z\n", `<p id="d">{{ page.date | date: "`+withZone+`" }}</p>`),
			})
			Expect(built(root, "index.html")).To(ContainSubstring(`<p id="d">2026-05-01 19:00 -1000</p>`),
				"05:00 UTC on May 2 is 19:00 on May 1 in Honolulu")
		})

		It("reads a custom front matter date in the site's zone", func() {
			root := newSite(zone, map[string]string{
				"content/index.md": page("eventStart: 2026-05-01 09:00:00\n", `<p id="d">{{ page.eventStart | date: "`+withZone+`" }}</p>`),
			})
			Expect(built(root, "index.html")).To(ContainSubstring(`<p id="d">2026-05-01 09:00 -1000</p>`))
		})

		It("reads TOML and JSON front matter dates in the site's zone", func() {
			root := newSite(zone, map[string]string{
				"content/index.md": "+++\ntitle = \"T\"\nlayout = \"default\"\ndate = 2026-05-01T09:00:00\n+++\n" +
					`<p id="d">{{ page.date | date: "` + withZone + `" }}</p>` + "\n",
				"content/json.md": "{\n  \"title\": \"J\",\n  \"layout\": \"default\",\n  \"date\": \"2026-05-01 09:00:00\"\n}\n" +
					`<p id="d">{{ page.date | date: "` + withZone + `" }}</p>` + "\n",
			})
			Expect(built(root, "index.html")).To(ContainSubstring(`<p id="d">2026-05-01 09:00 -1000</p>`), "TOML")
			b, err := os.ReadFile(filepath.Join(root, "_site", "json", "index.html"))
			Expect(err).NotTo(HaveOccurred())
			Expect(string(b)).To(ContainSubstring(`<p id="d">2026-05-01 09:00 -1000</p>`), "JSON")
		})

		It("reads data file dates in the site's zone", func() {
			root := newSite(zone, map[string]string{
				"data/events.yaml":   "start: 2026-05-01 09:00:00\n",
				"content/_data.yaml": "opens: 2026-05-01 10:00:00\n",
				"content/index.md": page("", `<p id="data">{{ site.data.events.start | date: "`+withZone+`" }}</p>`+
					"\n"+`<p id="dir">{{ page.opens | date: "`+withZone+`" }}</p>`),
			})
			html := built(root, "index.html")
			Expect(html).To(ContainSubstring(`<p id="data">2026-05-01 09:00 -1000</p>`), "data/")
			Expect(html).To(ContainSubstring(`<p id="dir">2026-05-01 10:00 -1000</p>`), "_data.yaml")
		})

		It("reads a date string given to the date filter in the site's zone", func() {
			root := newSite(zone, map[string]string{
				"content/index.md": page("", `<p id="d">{{ "2026-05-01 09:00:00" | date: "`+withZone+`" }}</p>`),
			})
			Expect(built(root, "index.html")).To(ContainSubstring(`<p id="d">2026-05-01 09:00 -1000</p>`))
		})
	})

	Context("showing dates", func() {
		It(`shows "now" in the site's zone`, func() {
			root := newSite(zone, map[string]string{
				"content/index.md": page("", `<p id="d">{{ "now" | date: "%z" }}</p>`),
			})
			Expect(built(root, "index.html")).To(ContainSubstring(`<p id="d">-1000</p>`))
		})

		It("uses the site's zone for the :year, :month and :day permalink tokens", func() {
			root := newSite(zone, map[string]string{
				// Tokens are expanded in a _data.yaml pattern. A front matter
				// permalink is used as written (PLAN.md → ResolveFromCascade).
				"content/posts/_data.yaml": "permalink: \"/:year/:month/:day/:slug/\"\n",
				"content/posts/late.md":    page("date: 2026-05-02T05:00:00Z\nslug: late\n", "Late"),
			})
			out, err := build(root)
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(filepath.Join(root, "_site", "2026", "05", "01", "late", "index.html")).To(BeAnExistingFile(),
				"05:00 UTC on May 2 is still May 1 in Honolulu")
			Expect(filepath.Join(root, "_site", "2026", "05", "02")).NotTo(BeADirectory())
		})
	})

	Context("going live", func() {
		// Five hours ago in UTC, written without an offset. Read as UTC it
		// has passed. Read in Honolulu it's 15 hours later, five hours from
		// now, so the page isn't live yet.
		It("reads publishDate without an offset in the site's zone", func() {
			soon := wallClock(time.Now().Add(-5 * time.Hour))
			root := newSite(zone, map[string]string{
				"content/index.md": page("", "Home"),
				"content/news.md":  page("publishDate: "+soon+"\n", "News"),
			})
			out, err := build(root)
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(filepath.Join(root, "_site", "news", "index.html")).NotTo(BeAnExistingFile(),
				"%s in Honolulu hasn't arrived yet", soon)
		})

		It("keeps the exact moment of a publishDate with an offset", func() {
			past := time.Now().Add(-5 * time.Hour).UTC().Format(time.RFC3339)
			root := newSite(zone, map[string]string{
				"content/index.md": page("", "Home"),
				"content/news.md":  page("publishDate: "+past+"\n", "News"),
			})
			out, err := build(root)
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(filepath.Join(root, "_site", "news", "index.html")).To(BeAnExistingFile())
		})
	})

	It("fails the build on an unknown zone, naming the key and the value", func() {
		root := newSite("timezone: Mars/Olympus_Mons\n", map[string]string{
			"content/index.md": page("", "Home"),
		})
		out, err := build(root)

		Expect(err).To(HaveOccurred())
		Expect(out).To(ContainSubstring("timezone"))
		Expect(out).To(ContainSubstring("Mars/Olympus_Mons"))
	})

	It("carries its own time zone database", func() {
		cmd := exec.Command("go", "list", "-deps", "github.com/zeroedin/alloy")
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))

		Expect(strings.Split(string(out), "\n")).To(ContainElement("time/tzdata"),
			"builds mustn't depend on the machine having a time zone database")
	})

	// YAML that reaches a date by an unusual route (found in review of #1570).
	// America/Los_Angeles is UTC-7 on May 1, during daylight saving.
	Context("YAML dates reached by other routes", func() {
		const la = "timezone: America/Los_Angeles\n"

		It("shows a date in a map with a non-string key in the site's zone", func() {
			root := newSite(la, map[string]string{
				"content/_data.yaml": "nested: {1: 2026-05-01}\n",
				"content/index.md":   page("", `<p id="raw">{{ page.nested[1] }}</p>`),
			})
			Expect(built(root, "index.html")).To(ContainSubstring(`<p id="raw">2026-05-01 00:00:00 -0700</p>`),
				"midnight on May 1 in Los Angeles, printed as is, not 07:00 UTC")
		})

		It("reads a date that's an alias to a date-shaped key in the site's zone", func() {
			root := newSite(la, map[string]string{
				"content/index.md": "---\ntitle: P\nlayout: default\n&release 2026-05-01: release\ndate: *release\n---\n" +
					`<p id="d">{{ page.date | date: "` + withZone + `" }}</p>` + "\n" +
					`<p id="k">{{ page["2026-05-01"] }}</p>` + "\n",
			})
			html := built(root, "index.html")
			Expect(html).To(ContainSubstring(`<p id="d">2026-05-01 00:00 -0700</p>`),
				"the alias is the date with no offset, read in Los Angeles, not 2026-04-30 17:00")
			Expect(html).To(ContainSubstring(`<p id="k">release</p>`), "the key it points to keeps its value")
		})
	})

	// Guards: without `timezone`, dates are read and shown in UTC, as before.
	Context("without a timezone", func() {
		It("reads and shows dates in UTC", func() {
			root := newSite("", map[string]string{
				"content/index.md": page("eventStart: 2026-05-01 09:00:00\n", `<p id="d">{{ page.eventStart | date: "`+withZone+`" }}</p>`),
			})
			Expect(built(root, "index.html")).To(ContainSubstring(`<p id="d">2026-05-01 09:00 +0000</p>`))
		})

		It("reads publishDate without an offset as UTC", func() {
			root := newSite("", map[string]string{
				"content/index.md": page("", "Home"),
				"content/news.md":  page("publishDate: "+wallClock(time.Now().Add(-5*time.Hour))+"\n", "News"),
			})
			out, err := build(root)
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(filepath.Join(root, "_site", "news", "index.html")).To(BeAnExistingFile())
		})
	})
})
