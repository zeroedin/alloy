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

	// dev runs alloy dev in root, and returns its output once it serves the site.
	dev := func(root string, flags ...string) *gbytes.Buffer {
		GinkgoHelper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		out := gbytes.NewBuffer()
		cmd := exec.Command(binary, append([]string{"dev", "--port", fmt.Sprint(port)}, flags...)...)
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

	edits := func(config, dir string) {
		DescribeTable("gives the output alloy build makes", func(edit func(root, dir string)) {
			want := newSite(config, dir)
			before := build(want)
			edit(want, dir)
			after := build(want)
			Expect(after).NotTo(Equal(before))

			root := newSite(config, dir)
			dev(root)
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

	// The page goes back to where it was, so nothing changed since the last
	// rebuild that worked. But the failed one deleted the page's file.
	It("writes a page that goes back to its old address after a rebuild that failed while writing", func() {
		root := newSite(oneLanguage, "content")
		out := dev(root)
		before := output(root)

		write(root, "_site/new", "a file where the page's folder has to be")
		write(root, "content/blog/post.md", page("permalink: /new/\n"))
		Eventually(out, 5*time.Second).Should(gbytes.Say("rebuild failed: writing output"))
		write(root, "content/blog/post.md", page("permalink: /first/\noutputs: [html, json]\naliases: [/first/alias/]\n"))
		Eventually(func() map[string]string { return output(root) }, 5*time.Second, 100*time.Millisecond).Should(Equal(before))
	})

	It("counts a page that is back at its address as rendered, not as cached too", func() {
		root := newSite(oneLanguage, "content")
		out := dev(root, "--verbose")
		post := filepath.Join(root, "content/blog/post.md")
		body, err := os.ReadFile(post)
		Expect(err).NotTo(HaveOccurred())

		Expect(os.Remove(post)).To(Succeed())
		Eventually(out, 5*time.Second).Should(gbytes.Say("rebuild complete"))
		write(root, "content/blog/post.md", string(body))
		Eventually(out, 5*time.Second).Should(gbytes.Say(`Built 1 pages in \S+ \(1 cached\)`))
	})

	// The page lists a format that it has no layout for, so Alloy never writes
	// it. A file at that address is someone else's.
	It("keeps a file that it didn't write, after a page is deleted", func() {
		root := newSite("build:\n  clean: false\n", "content")
		write(root, "content/gone.md", "---\ntitle: Gone\nlayout: false\npermalink: /gone/\noutputs: [html, json]\n---\nText\n")
		write(root, "_site/gone/index.json", "not from Alloy")
		dev(root)
		Expect(filepath.Join(root, "_site/gone/index.html")).To(BeAnExistingFile())

		remove(root, "content/gone.md")
		Eventually(filepath.Join(root, "_site/gone/index.html"), 5*time.Second, 100*time.Millisecond).ShouldNot(BeAnExistingFile())
		Expect(os.ReadFile(filepath.Join(root, "_site/gone/index.json"))).To(BeEquivalentTo("not from Alloy"))
	})

	It("keeps a page that takes a copied file's address, written with two slashes", func() {
		root := newSite(oneLanguage, "content")
		write(root, "content/docs/report.html", "<!DOCTYPE html>\n<html><body>Report</body></html>\n")
		out := dev(root)

		write(root, "content/docs/report.html", page("permalink: /docs//report.html\n"))
		Eventually(out, 5*time.Second).Should(gbytes.Say("rebuild complete"))
		Consistently(func() string {
			b, _ := os.ReadFile(filepath.Join(root, "_site/docs/report.html"))
			return string(b)
		}, time.Second, 100*time.Millisecond).Should(ContainSubstring("Text"))
	})

	It("copies an edited file next to a page when the content folder is outside the project", func() {
		folder := GinkgoT().TempDir()
		root := newSite("structure:\n  content: "+folder+"\n", "content")
		write(folder, "about.md", page(""))
		write(folder, "pic.txt", "one")
		out := dev(root)

		write(folder, "pic.txt", "two")
		Eventually(func() string { return output(root)["_site/pic.txt"] }, 5*time.Second, 100*time.Millisecond).Should(Equal("two"))
		Expect(string(out.Contents())).NotTo(ContainSubstring("conflict"))
	})

	// On a disk that ignores case, as most Macs and Windows have, both names are
	// one file. A hard link gives a file two names on any disk.
	DescribeTable("keeps the file of an address that changes only its case", func(source, before, after, oldName, newName string) {
		root := newSite(oneLanguage, "content")
		write(root, source, before)
		dev(root)
		oldPath, newPath := filepath.Join(root, "_site", oldName), filepath.Join(root, "_site", newName)
		Expect(os.MkdirAll(filepath.Dir(newPath), 0755)).To(Succeed())
		if _, err := os.Stat(newPath); err != nil {
			Expect(os.Link(oldPath, newPath)).To(Succeed())
		}

		write(root, source, after)
		content := func() string {
			b, _ := os.ReadFile(newPath)
			return string(b)
		}
		Eventually(content, 5*time.Second, 100*time.Millisecond).Should(ContainSubstring("Edited"))
		Consistently(oldPath, time.Second, 100*time.Millisecond).Should(BeAnExistingFile())
	},
		Entry("when a page moves", "content/case.md",
			page("permalink: /Case/\n"), page("permalink: /case/\n")+"Edited\n", "Case/index.html", "case/index.html"),
		Entry("when a copied HTML document becomes a page", "content/report.html",
			"<!DOCTYPE html>\n<html><body>Report</body></html>\n", page("permalink: /Report.html\n")+"Edited\n", "report.html", "Report.html"),
	)

	Describe("on a site with one language", func() { edits(oneLanguage, "content") })
	Describe("on a site with languages", func() { edits(languages, "content/fr") })
})
