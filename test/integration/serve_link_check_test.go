package integration_test

import (
	"encoding/json"
	"fmt"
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

// ── alloy serve checks links after a copy (issue #1684) ─────────────────
// alloy serve checked the links in a build and in a rebuild. A change to a
// static, asset or passthrough file only copies or removes that file, and
// then the links weren't checked: a page could link to a file that was gone,
// even with links.failOnBroken.
//
// See PLAN.md → "Broken internal links (issue #1561)".

var _ = Describe("alloy serve checks links after a copied file changes (issue #1684)", func() {
	var root, base string
	var session *gexec.Session
	var out *gbytes.Buffer

	write := func(rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}
	status := func(path string) int {
		resp, err := http.Get(base + path)
		if err != nil {
			return 0
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	// broken returns the targets under warnings in .alloy/build-errors.json.
	broken := func() []string {
		b, err := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
		if err != nil {
			return []string{err.Error()}
		}
		var report struct {
			Warnings []linkWarning `json:"warnings"`
		}
		if err := json.Unmarshal(b, &report); err != nil {
			return []string{err.Error()}
		}
		targets := []string{}
		for _, w := range report.Warnings {
			targets = append(targets, w.Target)
		}
		return targets
	}

	// start runs alloy serve on a site whose page links to static/manual.pdf,
	// and waits until the watcher copies a changed file.
	start := func(configExtra string) {
		GinkgoHelper()
		binary, err := gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)

		root = GinkgoT().TempDir()
		write("alloy.config.yaml", "title: X\nbaseURL: https://example.com\n"+configExtra)
		write("layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write("content/index.md", "---\ntitle: Home\n---\n[manual](/manual.pdf)\n")
		write("static/manual.pdf", "manual")

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		base = fmt.Sprintf("http://localhost:%d", port)

		out = gbytes.NewBuffer()
		cmd := exec.Command(binary, "serve", "--port", fmt.Sprint(port))
		cmd.Dir = root
		session, err = gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
		n := 0
		Eventually(func() int {
			n++
			write("static/ready.txt", fmt.Sprint(n))
			return status("/ready.txt")
		}, 15*time.Second, 250*time.Millisecond).Should(Equal(http.StatusOK), "the watcher never copied a file")
		Expect(broken()).To(BeEmpty())
	}

	It("warns when a linked file is deleted, and stops when it's back", func() {
		start("")
		Expect(os.Remove(filepath.Join(root, "static/manual.pdf"))).To(Succeed())
		Eventually(broken, 10*time.Second, 250*time.Millisecond).Should(Equal([]string{"/manual.pdf"}))
		// The warning is printed after the file is written.
		Eventually(func() string { return string(out.Contents()) }, 10*time.Second, 100*time.Millisecond).Should(ContainSubstring("broken link to /manual.pdf"))
		Expect(session).NotTo(gexec.Exit(), "a broken link is only a warning")

		write("static/manual.pdf", "manual")
		Eventually(broken, 10*time.Second, 250*time.Millisecond).Should(BeEmpty())
	})

	It("stops the server with links.failOnBroken", func() {
		start("links:\n  failOnBroken: true\n")
		Expect(os.Remove(filepath.Join(root, "static/manual.pdf"))).To(Succeed())
		Eventually(session, 10*time.Second).Should(gexec.Exit(1))
		Expect(string(out.Contents())).To(ContainSubstring("broken link to /manual.pdf"))
		Expect(broken()).To(Equal([]string{"/manual.pdf"}))
	})
})
