package integration_test

import (
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// ── alloy dev: old addresses, and files next to pages (issues #1824, #1825) ──
// In alloy dev, a page that moved or was deleted kept its old address until a
// restart, and an edited file next to a page kept its old content.
//
// Each edit here has to give the output folder that alloy build makes from the
// same files.
//
// See PLAN.md → "A page's old address goes away (issue #1824)" and "Files next
// to pages in alloy dev (issue #1825)".

var _ = Describe("alloy dev: old addresses, and files next to pages (issues #1824, #1825)", func() {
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
	remove := func(root, rel string) {
		GinkgoHelper()
		Expect(os.Remove(filepath.Join(root, rel))).To(Succeed())
	}
	page := func(extra string) string {
		return "---\ntitle: Page\nlayout: default\n" + extra + "---\nText\n"
	}

	// newSite has pages and a file in dir, the content folder or a language's.
	newSite := func(config, dir string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\n"+config)
		write(root, "layouts/default.liquid", "<p>{{ page.url }} {{ content }}</p>\n")
		write(root, "layouts/default.json.liquid", "{\"url\": \"{{ page.url }}\"}\n")
		write(root, dir+"/stays.md", page(""))
		write(root, dir+"/blog/post.md", page("permalink: /first/\noutputs: [html, json]\naliases: [/first/alias/]\n"))
		write(root, dir+"/blog/pic.txt", "one")
		return root
	}

	// output is every file in root's output but the sitemap, which only a full
	// build writes.
	output := func(root string) map[string]string {
		files := map[string]string{}
		filepath.WalkDir(filepath.Join(root, "_site"), func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && d.Name() != "sitemap.xml" {
				rel, _ := filepath.Rel(root, path)
				b, _ := os.ReadFile(path) // a rebuild can be writing it
				files[filepath.ToSlash(rel)] = string(b)
			}
			return nil
		})
		return files
	}

	build := func(root string) map[string]string {
		GinkgoHelper()
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
		return output(root)
	}

	edits := func(config, dir string) {
		DescribeTable("gives the output alloy build makes", func(edit func(root, dir string)) {
			want := newSite(config, dir)
			before := build(want)
			edit(want, dir)
			after := build(want)
			Expect(after).NotTo(Equal(before))

			root := newSite(config, dir)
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
			Expect(output(root)).To(Equal(before))

			edit(root, dir)
			Eventually(func() map[string]string { return output(root) }, 5*time.Second, 100*time.Millisecond).Should(Equal(after))
		},
			Entry("after a page moves", func(root, dir string) {
				write(root, dir+"/blog/post.md", page("permalink: /new/\noutputs: [html, json]\naliases: [/new/alias/]\n"))
			}),
			Entry("after a page moves and another takes its address", func(root, dir string) {
				write(root, dir+"/blog/post.md", page("permalink: /new/\n"))
				write(root, dir+"/stays.md", page("permalink: /first/\n"))
			}),
			Entry("after a page is deleted", func(root, dir string) {
				remove(root, dir+"/blog/post.md")
			}),
			Entry("after an edit to a file next to a page", func(root, dir string) {
				write(root, dir+"/blog/pic.txt", "two")
			}),
			Entry("after a new file next to a page", func(root, dir string) {
				write(root, dir+"/blog/new.txt", "new")
			}),
			Entry("after a file next to a page is deleted", func(root, dir string) {
				remove(root, dir+"/blog/pic.txt")
			}),
		)
	}

	Describe("on a site with one language", func() { edits(oneLanguage, "content") })
	Describe("on a site with languages", func() { edits(languages, "content/fr") })
})
