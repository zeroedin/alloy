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

// ── A conflict that a later change resolves (issue #1674) ───────────────
// In alloy dev, a static file that goes to another file's path shows a
// conflict in the overlay. Deleting the static file resolved it, but the
// overlay stayed until the next rebuild. It now goes away with the file.
//
// See PLAN.md → "A conflict that a later change resolves (issue #1674)".

var _ = Describe("A conflict that a later change resolves (issue #1674)", func() {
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
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\ntaxonomies:\n  tags:\n    layout: default\n")
		write("layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write("content/index.md", "---\ntitle: Home\nlayout: default\ntags: [a]\n---\nhome\n")
		write("content/about.md", "---\ntitle: About\nlayout: default\n---\nabout\n")
		write("content/blog/pic.txt", "next to a page")
		write("static/keep.txt", "x")
		write("assets/keep-asset.txt", "x")
	}

	const overlay = `id="alloy-error-overlay"`

	BeforeEach(func() {
		site()
		write("static/blog/keep.txt", "x") // the watcher knows the folder
		start("dev")
	})

	conflict := func(rel string) {
		GinkgoHelper()
		write(rel, "static")
		Eventually(home, 10*time.Second).Should(And(ContainSubstring(overlay), ContainSubstring(rel)))
	}

	It("clears the overlay when the file that caused it is deleted", func() {
		conflict("static/blog/pic.txt")
		Expect(os.Remove(filepath.Join(root, "static/blog/pic.txt"))).To(Succeed())

		Eventually(home, 10*time.Second).ShouldNot(ContainSubstring(overlay))
		Expect(home()).To(ContainSubstring("<body>"), "sanity: / is served as HTML")
		Expect(output("blog/pic.txt")).To(Equal("next to a page"))
	})

	It("keeps the other conflicts", func() {
		conflict("static/blog/pic.txt")
		conflict("assets/keep.txt") // static/keep.txt owns /keep.txt
		Expect(home()).To(ContainSubstring("static/blog/pic.txt"), "the first conflict is still there")

		Expect(os.Remove(filepath.Join(root, "assets/keep.txt"))).To(Succeed())
		Eventually(home, 10*time.Second).ShouldNot(ContainSubstring("assets/keep.txt"))
		Expect(home()).To(And(ContainSubstring(overlay), ContainSubstring("static/blog/pic.txt")))
	})

	It("keeps it when another static file changes", func() {
		conflict("static/blog/pic.txt")
		write("static/other.txt", "other")
		Eventually(output, 10*time.Second).WithArguments("other.txt").Should(Equal("other"))
		Consistently(home, time.Second).Should(ContainSubstring("static/blog/pic.txt"))
	})

	// Without the files of every folder, Alloy can't tell which paths are
	// free. The link to itself is a folder nobody can read, not even root.
	It("keeps the page when a folder can't be read (issue #1769)", func() {
		conflict("static/index.html")
		Expect(os.RemoveAll(filepath.Join(root, "assets"))).To(Succeed())
		Expect(os.Symlink("assets", filepath.Join(root, "assets"))).To(Succeed())

		write("content/about.md", "---\ntitle: About\nlayout: default\n---\nedited\n")
		Eventually(output, 10*time.Second).WithArguments("about/index.html").Should(ContainSubstring("edited"))
		Consistently(output, time.Second).WithArguments("index.html").Should(ContainSubstring("home"))
		Expect(string(out.Contents())).To(ContainSubstring("collecting output paths"), "sanity: the folder can't be read")
	})
})
