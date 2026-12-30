package integration_test

import (
	"fmt"
	"io/fs"
	"net"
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

// ── alloy dev: an edit to the tag pages' layout (issue #1830) ─────────────
// After an edit to a taxonomy's layout, alloy dev rendered every page but the
// taxonomy pages, which are the only ones that use it.
//
// A plugin stamps every page it gets, so a page whose stamp is new was
// rendered.
//
// See PLAN.md → "Taxonomy pages after a layout edit (issue #1830)".

var _ = Describe("alloy dev: an edit to the tag pages' layout (issue #1830)", func() {
	const (
		oneLanguage = ""
		languages   = "languages:\n  en:\n    root: true\n  fr: {}\n"
	)
	var binary string

	BeforeEach(func() {
		binary = buildAlloy()
	})

	write := func(root, rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	// pages maps the URL of each page in root's output to its HTML.
	pages := func(root string) map[string]string {
		out := map[string]string{}
		site := filepath.Join(root, "_site")
		filepath.WalkDir(site, func(path string, _ fs.DirEntry, err error) error {
			if err == nil && filepath.Base(path) == "index.html" {
				b, _ := os.ReadFile(path) // a rebuild can be writing it
				out[strings.TrimSuffix(strings.TrimPrefix(filepath.ToSlash(path), filepath.ToSlash(site)), "index.html")] = string(b)
			}
			return nil
		})
		return out
	}

	stamp := regexp.MustCompile(`<!-- stamp [^>]* -->`)

	DescribeTable("renders these pages again", func(config string, dirs []string, rel, body string, want ...string) {
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\ntaxonomies:\n  tags: {}\n"+config)
		write(root, "layouts/default.liquid", "{{ content }}")
		write(root, "layouts/tags.liquid", `first {{ taxonomy.term }} {% include "partials/foot" %}`)
		write(root, "layouts/partials/foot.liquid", "foot")
		write(root, "plugins/stamp.js", `export default function (alloy) {
  alloy.hook("onPageRendered", {}, (page) => {
    page.html += "<!-- stamp " + Date.now() + "-" + Math.random() + " -->";
    return page;
  });
}
`)
		for _, dir := range dirs {
			write(root, dir+"/post.md", "---\ntitle: Post\nlayout: default\ntags: [x]\n---\nPost\n")
			write(root, dir+"/other.md", "---\ntitle: Other\nlayout: default\n---\nOther\n")
		}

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
		before := pages(root)

		write(root, rel, body)
		Eventually(out, 10*time.Second).Should(gbytes.Say("rebuild complete"))
		after := pages(root)
		rendered := []string{}
		for url, html := range after {
			Expect(stamp.FindString(html)).NotTo(BeEmpty(), "the plugin must stamp the pages")
			if stamp.FindString(html) != stamp.FindString(before[url]) {
				rendered = append(rendered, url)
			}
			if strings.Contains(url, "/tags/") {
				Expect(html).To(ContainSubstring("edited"), url)
			}
		}
		Expect(rendered).To(ConsistOf(want))
	},
		Entry("the tag pages alone, after an edit to their layout", oneLanguage, []string{"content"},
			"layouts/tags.liquid", "edited {{ taxonomy.term }}", "/tags/", "/tags/x/"),
		Entry("the tag pages of each language alone, after an edit to their layout", languages, []string{"content/en", "content/fr"},
			"layouts/tags.liquid", "edited {{ taxonomy.term }}", "/tags/", "/tags/x/", "/fr/tags/", "/fr/tags/x/"),
		Entry("the tag pages too, after an edit to a partial", oneLanguage, []string{"content"},
			"layouts/partials/foot.liquid", "edited", "/post/", "/other/", "/tags/", "/tags/x/"),
	)
})
