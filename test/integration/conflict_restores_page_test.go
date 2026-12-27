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

// ── A page's address after a conflict (issue #1758) ─────────────────────
// In alloy dev, page A can take page B's address with an alias or a
// permalink. That's a conflict, and one of them is written there. Once A is
// fixed or deleted, B has to be back at its address without an edit to B.
//
// See PLAN.md → "A page's address after a conflict (issue #1758)".

var _ = Describe("A page's address after a conflict (issue #1758)", func() {
	var (
		root string
		out  *gbytes.Buffer
	)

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

	errorsFile := func() string {
		b, _ := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
		return string(b)
	}

	pageA := func(extra string) {
		GinkgoHelper()
		write("content/a.md", "---\ntitle: A\nlayout: default\n"+extra+"---\nfrom page A\n")
	}

	BeforeEach(func() {
		binary, err := gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
		root = GinkgoT().TempDir()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write("layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write("content/index.md", "---\ntitle: Home\nlayout: default\n---\nhome\n")
		write("content/b.md", "---\ntitle: B\nlayout: default\n---\nfrom page B [gone](/gone/)\n")
		pageA("")

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		out = gbytes.NewBuffer()
		cmd := exec.Command(binary, "dev", "--port", fmt.Sprint(port))
		cmd.Dir = root
		session, err := gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
		Expect(output("b/index.html")).To(ContainSubstring("from page B"))
	})

	DescribeTable("brings the other page back",
		func(taken string, fix func()) {
			pageA(taken)
			Eventually(errorsFile, 15*time.Second, 100*time.Millisecond).Should(ContainSubstring("output path conflict"))

			fix()
			Eventually(errorsFile, 15*time.Second, 100*time.Millisecond).ShouldNot(ContainSubstring("output path conflict"))
			Eventually(output, 5*time.Second, 100*time.Millisecond).WithArguments("b/index.html").Should(ContainSubstring("from page B"))
			Eventually(errorsFile, 5*time.Second, 100*time.Millisecond).Should(ContainSubstring("/gone/"), "page B's broken link is listed again")
		},
		Entry("when an alias is taken out", "aliases: [\"/b/\"]\n", func() { pageA("") }),
		Entry("when a permalink is taken out", "permalink: /b/\n", func() { pageA("") }),
		Entry("when the page with the alias is deleted", "aliases: [\"/b/\"]\n", func() { Expect(os.Remove(filepath.Join(root, "content/a.md"))).To(Succeed()) }),
		Entry("when the page with the permalink is deleted", "permalink: /b/\n", func() { Expect(os.Remove(filepath.Join(root, "content/a.md"))).To(Succeed()) }),
	)

	It("does so after another rebuild in between", func() {
		pageA("permalink: /b/\n")
		Eventually(errorsFile, 15*time.Second, 100*time.Millisecond).Should(ContainSubstring("output path conflict"))
		write("content/index.md", "---\ntitle: Home\nlayout: default\n---\nhome again\n")
		Eventually(output, 15*time.Second, 100*time.Millisecond).WithArguments("index.html").Should(ContainSubstring("home again"))

		pageA("")
		Eventually(output, 10*time.Second, 100*time.Millisecond).WithArguments("b/index.html").Should(ContainSubstring("from page B"))
		Expect(output("a/index.html")).To(ContainSubstring("from page A"))
	})
})
