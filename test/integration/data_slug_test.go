package integration_test

import (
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

// ── A slug in a _data.yaml doesn't reach page.slug (issue #1572) ───────
// A _data.yaml copies its keys into the front matter of every page in its
// folder, after each page's URL has been worked out. A slug there never
// reached the URL, but it did reach page.slug, so a link built from
// page.slug pointed at a page that doesn't exist. page.slug now ignores it
// and stays the page's :slug value (issue #1569), and the build warns, once
// for each _data.yaml that sets slug. URLs don't change.
//
// See PLAN.md → "slug in a _data.yaml (issue #1572)".

var _ = Describe("a slug in a _data.yaml doesn't reach page.slug (issue #1572)", func() {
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

	built := func(root, rel string) string {
		GinkgoHelper()
		b, err := os.ReadFile(filepath.Join(root, "_site", rel))
		Expect(err).NotTo(HaveOccurred(), "the build must write %s", rel)
		return string(b)
	}

	// newSite makes a blog folder whose _data.yaml sets slug: foo, with two
	// pages that have titles and no slug of their own. The date in the
	// pattern makes the folder a collection.
	newSite := func(layout string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: https://example.com\n")
		write(root, "layouts/default.liquid", layout)
		write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\nHome\n")
		write(root, "content/blog/_data.yaml", "slug: foo\npermalink: \"/blog/:year/:slug/\"\n")
		write(root, "content/blog/post.md", "---\ntitle: Post\nlayout: default\ndate: 2026-01-02\n---\nPost\n")
		write(root, "content/blog/other.md", "---\ntitle: Other\nlayout: default\ndate: 2026-01-01\n---\nOther\n")
		return root
	}

	build := func(root string) string {
		GinkgoHelper()
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), "a slug in a _data.yaml warns, it doesn't fail the build:\n%s", out)
		return string(out)
	}

	const shown = `<html><body><p id="slug">[{{ page.slug }}]</p>{{ content }}</body></html>`

	It("gives the page's own slug in a layout", func() {
		root := newSite(shown)
		build(root)

		Expect(built(root, "blog/2026/post/index.html")).To(ContainSubstring(`<p id="slug">[post]</p>`))
		Expect(built(root, "blog/2026/other/index.html")).To(ContainSubstring(`<p id="slug">[other]</p>`))
	})

	It("gives each page's own slug in a list of pages", func() {
		root := newSite(`<html><body><p id="list">{% for p in collections.blog %}{{ p.slug }};{% endfor %}</p>{{ content }}</body></html>`)
		build(root)

		Expect(built(root, "index.html")).To(ContainSubstring(`<p id="list">post;other;</p>`))
	})

	It("warns once, naming the _data.yaml", func() {
		root := newSite(shown)
		out := build(root)

		var warnings []string
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, "warning") && strings.Contains(line, filepath.Join("content", "blog", "_data.yaml")) {
				warnings = append(warnings, line)
			}
		}
		Expect(warnings).To(HaveLen(1), "one warning for the file, not one for each page:\n%s", out)
		Expect(warnings[0]).To(ContainSubstring("slug"))
	})

	// alloy dev loads the _data.yaml files again on each rebuild. An author
	// who has seen the warning doesn't need it after every edit.
	It("warns once in alloy dev, not on each rebuild", func() {
		root := newSite(shown)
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
		Eventually(out, 30*time.Second).Should(gbytes.Say("Serving at"))

		// The watcher starts after "Serving at", so edit until a rebuild
		// runs, then edit once more for a second one.
		rebuilds := func() int { return strings.Count(string(out.Contents()), "rebuild complete") }
		n := 0
		edit := func() {
			n++
			write(root, "content/blog/post.md", fmt.Sprintf("---\ntitle: Post\nlayout: default\ndate: 2026-01-02\nn: %d\n---\nPost %d\n", n, n))
		}
		Eventually(func() int { edit(); return rebuilds() }, 20*time.Second, 500*time.Millisecond).Should(BeNumerically(">=", 1))
		seen := rebuilds()
		edit()
		Eventually(rebuilds, 20*time.Second).Should(BeNumerically(">", seen))

		warnings := 0
		for _, line := range strings.Split(string(out.Contents()), "\n") {
			if strings.Contains(line, "warning") && strings.Contains(line, filepath.Join("content", "blog", "_data.yaml")) {
				warnings++
			}
		}
		Expect(warnings).To(Equal(1), "one warning for the whole run:\n%s", out.Contents())
	})

	// Guards: what already works stays the same.
	It("keeps the URLs (guard)", func() {
		root := newSite(shown)
		build(root)

		Expect(filepath.Join(root, "_site", "blog", "2026", "post", "index.html")).To(BeAnExistingFile())
		Expect(filepath.Join(root, "_site", "blog", "2026", "other", "index.html")).To(BeAnExistingFile())
		Expect(filepath.Join(root, "_site", "blog", "2026", "foo")).NotTo(BeAnExistingFile())
	})

	It("keeps a page's own front matter slug (guard)", func() {
		root := newSite(shown)
		write(root, "content/blog/post.md", "---\ntitle: Post\nslug: chosen\nlayout: default\ndate: 2026-01-02\n---\nPost\n")
		build(root)

		Expect(built(root, "blog/2026/chosen/index.html")).To(ContainSubstring(`<p id="slug">[chosen]</p>`))
	})

	It("doesn't warn when no _data.yaml sets slug (guard)", func() {
		root := newSite(shown)
		write(root, "content/blog/_data.yaml", "permalink: \"/blog/:year/:slug/\"\n")
		out := build(root)

		Expect(out).NotTo(ContainSubstring("_data.yaml"))
	})
})
