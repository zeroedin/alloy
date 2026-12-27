package integration_test

import (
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

// ── A folder added while alloy dev or alloy serve runs (issue #1673) ────
// A folder copied or moved into static/ or assets/ came with its files, but
// the watcher only reported the folder. Alloy tried to copy it as a file: that
// left an empty file with the folder's name in the output, and none of the
// folder's files. Now the output has what a build of the same files makes.
//
// See PLAN.md → "Folders added while the server runs (issue #1673)".

var _ = Describe("A folder added while the server runs (issue #1673)", func() {
	var (
		binary, root, base string
		out                *gbytes.Buffer
		session            *gexec.Session
	)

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

	output := func(rel string) string {
		b, _ := os.ReadFile(filepath.Join(root, "_site", rel))
		return string(b)
	}

	// start runs command until its watcher reports changes. "Serving at"
	// prints before the watcher has registered its folders, so this writes a
	// file until its copy is served.
	start := func(command string) {
		GinkgoHelper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		base = fmt.Sprintf("http://localhost:%d", port)
		out = gbytes.NewBuffer()
		cmd := exec.Command(binary, command, "--port", fmt.Sprint(port))
		cmd.Dir = root
		session, err = gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
		Eventually(func() string {
			write("static/ping.txt", "ping")
			return output("ping.txt")
		}, 15*time.Second, 250*time.Millisecond).Should(Equal("ping"))
	}

	home := func() string {
		resp, err := http.Get(base + "/")
		if err != nil {
			return ""
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}

	site := func() {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\npassthrough:\n  - from: vendor\n    to: lib\n")
		write("layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write("content/index.md", "---\ntitle: Home\nlayout: default\n---\nhome\n")
		write("content/blog/pic.txt", "next to a page")
		write("static/keep.txt", "x")
		write("assets/keep-asset.txt", "x")
		write("vendor/keep.txt", "x")
	}

	// add moves a folder that already has its files to a place in the site,
	// so the watcher can't see the files being written.
	add := func(to string, files map[string]string) {
		GinkgoHelper()
		ready, err := os.MkdirTemp(root, ".ready")
		Expect(err).NotTo(HaveOccurred())
		rel, err := filepath.Rel(root, ready)
		Expect(err).NotTo(HaveOccurred())
		for name, body := range files {
			write(filepath.Join(rel, "new", name), body)
		}
		Expect(os.Rename(filepath.Join(ready, "new"), filepath.Join(root, to))).To(Succeed())
	}

	for _, command := range []string{"dev", "serve"} {
		It("copies its files, and those in its folders ("+command+")", func() {
			site()
			start(command)

			files := map[string]string{"a.txt": "A", "deep/b.txt": "B"}
			add("static/icons", files)
			add("assets/fonts", files)
			add("vendor/js", files)
			for _, dir := range []string{"icons", "fonts", "lib/js"} {
				Eventually(output, 10*time.Second).WithArguments(dir+"/a.txt").Should(Equal("A"), dir)
				Eventually(output, 10*time.Second).WithArguments(dir+"/deep/b.txt").Should(Equal("B"), dir)
			}

			write("static/icons/deep/b.txt", "edited")
			Eventually(output, 10*time.Second).WithArguments("icons/deep/b.txt").Should(Equal("edited"),
				"the watcher must watch the new folder too")
		})

		It("moves the files of a renamed folder ("+command+")", func() {
			site()
			write("static/icons/a.txt", "A")
			start(command)
			Expect(output("icons/a.txt")).To(Equal("A"))

			Expect(os.Rename(filepath.Join(root, "static/icons"), filepath.Join(root, "static/images"))).To(Succeed())
			Eventually(output, 10*time.Second).WithArguments("images/a.txt").Should(Equal("A"))
			Eventually(filepath.Join(root, "_site/icons/a.txt"), 10*time.Second).ShouldNot(BeAnExistingFile(),
				"a build of these files doesn't make /icons/a.txt")
		})

		// A build leaves out a folder that exclude names, with everything in it.
		It("leaves out a folder that exclude names ("+command+")", func() {
			site()
			write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\npassthrough:\n  - from: vendor\n    to: lib\n    exclude: [private]\n")
			write("vendor/private/key.txt", "key")
			start(command)
			secret := []string{"lib/private/key.txt", "lib/js/private/key.txt", "lib/js/private/deep/key.txt"}
			Expect(filepath.Join(root, "_site", secret[0])).NotTo(BeAnExistingFile())

			write("vendor/private/key.txt", "edited")
			add("vendor/js", map[string]string{"a.txt": "A", "private/key.txt": "key", "private/deep/key.txt": "key"})
			Eventually(output, 10*time.Second).WithArguments("lib/js/a.txt").Should(Equal("A"))
			write("vendor/last.txt", "last")
			Eventually(output, 10*time.Second).WithArguments("lib/last.txt").Should(Equal("last"))
			for _, rel := range secret {
				Expect(filepath.Join(root, "_site", rel)).NotTo(BeAnExistingFile(), "a build of these files doesn't make /"+rel)
			}
		})
	}

	It("shows a conflict of one of its files in alloy dev", func() {
		site()
		start("dev")
		add("static/blog", map[string]string{"pic.txt": "static", "other.txt": "other"})

		Eventually(home, 10*time.Second).Should(ContainSubstring("output path conflict"))
		Expect(home()).To(ContainSubstring("static/blog/pic.txt"))
		Expect(output("blog/pic.txt")).To(Equal("next to a page"))
		Expect(output("blog/other.txt")).To(Equal("other"), "only the file with the conflict is left out")
	})

	It("stops alloy serve for a conflict of one of its files", func() {
		site()
		start("serve")
		add("static/blog", map[string]string{"pic.txt": "static"})

		Eventually(session, 15*time.Second).Should(gexec.Exit(1))
		Expect(string(out.Contents())).To(ContainSubstring("output path conflict: blog/pic.txt"))
	})
})
