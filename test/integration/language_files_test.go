package integration_test

import (
	"fmt"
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

// ── Files next to pages, by language (issue #1655) ──────────────────────
// On a site with languages, content/en/blog/pic.txt stopped the build: Alloy
// found it in the language's folder, then looked for it in content/. It now
// goes where the language's pages go: to /blog/pic.txt for the root language,
// and to /fr/blog/pic.txt for any other.
//
// See PLAN.md → "Files next to pages (issue #1655)".

var _ = Describe("Files next to pages on a site with languages (issue #1655)", func() {
	var binary, root string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
		root = GinkgoT().TempDir()
	})

	write := func(rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	// site writes a site with an English and a French page. en holds the
	// settings of English.
	site := func(en string) {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\nlanguages:\n  en: "+en+"\n  fr: {}\n")
		write("layouts/default.liquid", "{{ content }}\n")
		for _, lang := range []string{"en", "fr"} {
			write("content/"+lang+"/blog/index.md", "---\ntitle: Blog\nlayout: default\n---\n"+lang+"\n")
		}
	}

	build := func() (string, error) {
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	output := func(rel string) string {
		b, _ := os.ReadFile(filepath.Join(root, "_site", rel))
		return string(b)
	}

	It("puts each language's file next to its pages", func() {
		site("{root: true}")
		write("content/en/blog/pic.txt", "English")
		write("content/fr/blog/pic.txt", "French")

		out, err := build()
		Expect(err).NotTo(HaveOccurred(), out)
		Expect(output("blog/pic.txt")).To(Equal("English"))
		Expect(output("fr/blog/pic.txt")).To(Equal("French"))
		Expect(filepath.Join(root, "_site/en")).NotTo(BeADirectory())
	})

	It("puts a file under the prefix of a language without root", func() {
		site("{}")
		write("content/en/blog/pic.txt", "English")

		out, err := build()
		Expect(err).NotTo(HaveOccurred(), out)
		Expect(output("en/blog/pic.txt")).To(Equal("English"))
		Expect(filepath.Join(root, "_site/blog")).NotTo(BeADirectory())
	})

	It("copies the language's own file, not one with the same name in content/", func() {
		site("{root: true}")
		write("content/blog/pic.txt", "in no language")
		write("content/fr/blog/pic.txt", "French")

		out, err := build()
		Expect(err).NotTo(HaveOccurred(), out)
		Expect(output("fr/blog/pic.txt")).To(Equal("French"))
		Expect(filepath.Join(root, "_site/blog/pic.txt")).NotTo(BeAnExistingFile())
	})

	It("names the files where they are when two go to the same place", func() {
		site("{root: true}")
		write("content/en/fr/pic.txt", "English")
		write("content/fr/pic.txt", "French")

		out, err := build()
		Expect(err).To(HaveOccurred(), "both go to /fr/pic.txt")
		Expect(out).To(And(
			ContainSubstring("fr/pic.txt is claimed by"),
			ContainSubstring("content/en/fr/pic.txt"),
			ContainSubstring("content/fr/pic.txt"),
		))
	})

	It("shows an edit in alloy dev", func() {
		site("{root: true}")
		write("content/en/blog/pic.txt", "English")
		write("content/fr/blog/pic.txt", "French")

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

		// "Serving at" prints before the watcher has registered its folders,
		// so each check writes the file again.
		shows := func(source, target string) {
			GinkgoHelper()
			Eventually(func() string {
				write(source, "edited")
				return output(target)
			}, 15*time.Second, 250*time.Millisecond).Should(Equal("edited"))
		}
		shows("content/en/blog/pic.txt", "blog/pic.txt")
		Expect(output("fr/blog/pic.txt")).To(Equal("French"))
		shows("content/fr/blog/pic.txt", "fr/blog/pic.txt")
	})
})
