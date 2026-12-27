package integration_test

import (
	"encoding/json"
	"fmt"
	"io"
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

// ── Build errors name where a failing value came from (issue #1543) ─────
// When a template fails, the error says where each page.* and site.* value
// on the failing line came from, and the value a pagination `as:` variable
// holds: the file and the line where it's known, or the plugin and hook that
// set it. It adds `values` to the structured error from #1542, so it shows in
// the terminal, the alloy dev overlay and .alloy/build-errors.json:
//
//	{"name": "page.count", "file": "content/blog/_data.yaml", "line": 2}
//	{"name": "page.count", "plugin": "plugins/zero.js", "hook": "onContentLoaded"}
//
// Only the layer whose value the page used is named. Alloy works it out only
// after a failure, so a build that passes pays nothing.
//
// See PLAN.md → "Where a failing value came from (issue #1543)".

type valueSource struct {
	Name   string `json:"name"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Plugin string `json:"plugin"`
	Hook   string `json:"hook"`
}

type tracedError struct {
	Message string        `json:"message"`
	Values  []valueSource `json:"values"`
}

var _ = Describe("Build errors name where a failing value came from (issue #1543)", func() {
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

	// newSite makes a site whose layout has failing on its third line, and a
	// blog post with the given front matter.
	newSite := func(failing, postFrontMatter string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write(root, "layouts/default.liquid", "<html>\n<body>\n"+failing+"\n{{ content }}\n</body></html>\n")
		write(root, "layouts/plain.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", "---\ntitle: Home\nlayout: plain\n---\nHome\n")
		write(root, "content/blog/post.md", "---\ntitle: Post\nlayout: default\n"+postFrontMatter+"---\nPost\n")
		return root
	}

	// failed builds root, expects it to fail, and returns the terminal output
	// and the error in .alloy/build-errors.json.
	failed := func(root string) (string, tracedError) {
		GinkgoHelper()
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
		b, err := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
		Expect(err).NotTo(HaveOccurred(), "issue #1542 writes .alloy/build-errors.json")
		var report struct {
			Errors []tracedError `json:"errors"`
		}
		Expect(json.Unmarshal(b, &report)).To(Succeed())
		Expect(report.Errors).To(HaveLen(1))
		return string(out), report.Errors[0]
	}

	It("names the _data.yaml a page inherited the value from, and its line", func() {
		root := newSite("{{ 10 | divided_by: page.count }}", "")
		write(root, "content/blog/_data.yaml", "layout: default\ncount: 0\n")
		out, e := failed(root)

		Expect(e.Values).To(ConsistOf(valueSource{Name: "page.count", File: "content/blog/_data.yaml", Line: 2}))
		Expect(out).To(ContainSubstring("page.count came from content/blog/_data.yaml, line 2"))
	})

	It("names only the layer whose value the page used", func() {
		root := newSite("{{ 10 | divided_by: page.count }}", "count: 0\n")
		write(root, "content/blog/_data.yaml", "count: 5\n")
		_, e := failed(root)

		Expect(e.Values).To(ConsistOf(valueSource{Name: "page.count", File: "content/blog/post.md", Line: 4}),
			"front matter wins over _data.yaml, so the front matter is the file to fix")
	})

	It("names a global data file", func() {
		root := newSite("{{ 10 | divided_by: site.data.settings.count }}", "")
		write(root, "data/settings.yaml", "name: X\ncount: 0\n")
		out, e := failed(root)

		Expect(e.Values).To(ConsistOf(valueSource{Name: "site.data.settings.count", File: "data/settings.yaml", Line: 2}))
		Expect(out).To(ContainSubstring("site.data.settings.count came from data/settings.yaml, line 2"))
	})

	It("names a list item by its index", func() {
		root := newSite("{{ 10 | divided_by: site.data.team[1].count }}", "")
		write(root, "data/team.yaml", "- name: ann\n  count: 3\n- name: bo\n  count: 0\n")
		_, e := failed(root)

		Expect(e.Values).To(ConsistOf(valueSource{Name: "site.data.team[1].count", File: "data/team.yaml", Line: 4}))
	})

	It("names only the file of a TOML data file, when the line isn't known", func() {
		root := newSite("{{ 10 | divided_by: site.data.settings.count }}", "")
		write(root, "data/settings.toml", "name = \"X\"\ncount = 0\n")
		_, e := failed(root)

		Expect(e.Values).To(HaveLen(1))
		Expect(e.Values[0].Name).To(Equal("site.data.settings.count"))
		Expect(e.Values[0].File).To(Equal("data/settings.toml"))
	})

	It("names every value on the failing line", func() {
		root := newSite("{{ page.total | divided_by: page.count }}", "total: 10\n")
		write(root, "content/blog/_data.yaml", "count: 0\n")
		_, e := failed(root)

		Expect(e.Values).To(ConsistOf(
			valueSource{Name: "page.total", File: "content/blog/post.md", Line: 4},
			valueSource{Name: "page.count", File: "content/blog/_data.yaml", Line: 1},
		))
	})

	It("names the plugin and hook that set a value", func() {
		root := newSite("{{ 10 | divided_by: page.count }}", "count: 5\n")
		write(root, "plugins/zero.js", `export default function(alloy) {
  alloy.hook('onContentLoaded', { pages: true, pageFields: ["*"] }, function(pages) {
    for (const p of pages) { if (p.frontMatter.title === 'Post') p.frontMatter.count = 'none'; }
    return pages;
  });
}`)
		out, e := failed(root)

		Expect(e.Values).To(ConsistOf(valueSource{Name: "page.count", Plugin: "plugins/zero.js", Hook: "onContentLoaded"}),
			"the hook changed the front matter's value, so the plugin is what to look at")
		Expect(out).To(ContainSubstring("page.count was set by plugins/zero.js in onContentLoaded"))
	})

	It("names the data a pagination variable came from", func() {
		root := newSite("{{ 10 | divided_by: member.count }}", "")
		write(root, "data/team.yaml", "- name: ann\n  count: 0\n")
		write(root, "content/blog/post.md", "---\ntitle: Post\nlayout: default\npagination:\n  data: site.data.team\n  perPage: 1\n  as: member\n---\nPost\n")
		_, e := failed(root)

		Expect(e.Values).To(ConsistOf(valueSource{Name: "member.count", File: "data/team.yaml", Line: 2}))
	})

	It("shows where the value came from in alloy dev's overlay", func() {
		root := newSite("{{ 10 | divided_by: page.count }}", "")
		write(root, "content/blog/_data.yaml", "layout: default\ncount: 0\n")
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

		resp, err := http.Get(fmt.Sprintf("http://localhost:%d/", port))
		Expect(err).NotTo(HaveOccurred())
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		Expect(err).NotTo(HaveOccurred())
		Expect(string(body)).To(ContainSubstring("page.count came from content/blog/_data.yaml, line 2"))
	})
})
