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

// ── alloy dev says when it waits for onDevServerStart (issue #1721) ──────
// alloy dev can't go on until an onDevServerStart hook ends. When the hook
// runs past plugins.timeout, alloy dev warns right away and names the plugin
// and the hook, at startup and when it loads an edited plugin again.
//
// The hooks here end after 4 seconds, not never, so that alloy dev can stop
// by itself at the end of a spec.
//
// See PLAN.md → "Serving at" means that changes are seen (issue #1715).

var _ = Describe("alloy dev says when it waits for onDevServerStart (issue #1721)", func() {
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

	const nodeRuntime = "export const runtime = \"node\";\n"

	plugin := func(runtime, body string) {
		GinkgoHelper()
		write("plugins/prepare.js", runtime+"export default function (alloy) {\n"+
			"  alloy.hook(\"onDevServerStart\", {}, () => {"+body+"});\n}\n")
	}

	const slow = " for (const end = Date.now() + 4000; Date.now() < end; ); "

	// dev starts alloy dev with a time limit of half a second for hooks.
	dev := func() *gbytes.Buffer {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\nplugins:\n  timeout: 500\n")
		write("layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write("content/index.md", "---\ntitle: Home\n---\nHome\n")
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
			Eventually(session, 15*time.Second).Should(gexec.Exit())
		})
		return out
	}

	const warning = `warning: .*prepare\.js.*onDevServerStart.*500ms`

	DescribeTable("warns at startup, before the hook ends",
		func(runtime string) {
			if runtime != "" {
				if _, err := exec.LookPath("node"); err != nil {
					Skip("Node.js is not installed")
				}
			}
			plugin(runtime, slow)
			out := dev()
			Eventually(func() string { return string(out.Contents()) }, 30*time.Second, 100*time.Millisecond).Should(MatchRegexp(`Serving at http://localhost:\d+`))
			before, _, _ := strings.Cut(string(out.Contents()), "Serving at")
			Expect(before).To(MatchRegexp(warning), "the warning says why the address isn't there yet")
		},
		Entry("for a Node plugin", nodeRuntime),
		Entry("for a plugin without Node", ""),
	)

	It("warns when it loads an edited plugin again", func() {
		plugin("", "")
		out := dev()
		Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
		plugin("", slow)
		Eventually(out, 3*time.Second).Should(gbytes.Say(warning), "the warning comes before the hook ends")
	})

	It("gives no warning when the hook ends in time", func() {
		plugin("", " for (const end = Date.now() + 100; Date.now() < end; ); ")
		out := dev()
		Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
		Expect(string(out.Contents())).NotTo(ContainSubstring("warning"))
	})
})
