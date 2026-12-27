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

// ── A file in more than one passthrough entry (issue #1761) ─────────────
// A build copies a file for each passthrough entry that takes it. In
// alloy dev and alloy serve, a changed file was only copied for the first
// entry whose folder it's in, and not at all when that one excludes it.
//
// See PLAN.md → "A file in more than one passthrough entry (issue #1761)".

var _ = Describe("A file in more than one passthrough entry (issue #1761)", func() {
	DescribeTable("copies a changed file for each entry that takes it",
		func(command, exclude string) {
			binary, err := gexec.Build("github.com/zeroedin/alloy")
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(gexec.CleanupBuildArtifacts)
			root := GinkgoT().TempDir()
			write := func(rel, body string) {
				GinkgoHelper()
				path := filepath.Join(root, rel)
				Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
				Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
			}
			output := func(rel string) string {
				b, err := os.ReadFile(filepath.Join(root, "_site", rel))
				if err != nil {
					return "none"
				}
				return string(b)
			}
			write("alloy.config.yaml", `title: X
baseURL: http://localhost
passthrough:
  - from: vendor
    to: lib
    exclude: ["`+exclude+`"]
  - from: vendor
    to: copy
  - from: vendor/fonts
    to: fonts
`)
			write("layouts/default.liquid", "<html><body>{{ content }}</body></html>")
			write("content/index.md", "---\ntitle: Home\nlayout: default\n---\nhome\n")
			write("vendor/a.js", "old")
			write("vendor/fonts/b.woff2", "old")

			ln, err := net.Listen("tcp", "127.0.0.1:0")
			Expect(err).NotTo(HaveOccurred())
			port := ln.Addr().(*net.TCPAddr).Port
			ln.Close()
			out := gbytes.NewBuffer()
			cmd := exec.Command(binary, command, "--port", fmt.Sprint(port))
			cmd.Dir = root
			session, err := gexec.Start(cmd, out, out)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(func() {
				session.Interrupt()
				Eventually(session, 10*time.Second).Should(gexec.Exit())
			})
			Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))

			outputs := func() []string {
				return []string{output("lib/a.js"), output("copy/a.js"), output("lib/fonts/b.woff2"), output("copy/fonts/b.woff2"), output("fonts/b.woff2")}
			}
			Expect(outputs()).To(Equal([]string{"old", "old", "none", "old", "old"}), "what a build copies")

			write("vendor/a.js", "new")
			write("vendor/fonts/b.woff2", "new")
			Eventually(outputs, 10*time.Second, 100*time.Millisecond).Should(Equal([]string{"new", "new", "none", "new", "new"}), "after an edit")

			Expect(os.Remove(filepath.Join(root, "vendor/a.js"))).To(Succeed())
			Expect(os.Remove(filepath.Join(root, "vendor/fonts/b.woff2"))).To(Succeed())
			Eventually(outputs, 10*time.Second, 100*time.Millisecond).Should(Equal([]string{"none", "none", "none", "none", "none"}), "after they're deleted")
		},
		Entry("in alloy dev, with a folder's name in exclude", "dev", "fonts"),
		Entry("in alloy dev, with a pattern for its files", "dev", "fonts/**"),
		Entry("in alloy serve, with a folder's name in exclude", "serve", "fonts"),
		Entry("in alloy serve, with a pattern for its files", "serve", "fonts/**"),
	)
})
