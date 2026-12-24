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

// ── alloy dev shows a broken data file (issue #1608) ───────────────────
// A data file that can't be parsed fails alloy build (issue #982). When one
// broke while alloy dev was running, the rebuild logged a warning, kept the
// old data and reported "rebuild complete", and the browser showed nothing.
// The pages still render with the last good data (issues #719 and #1018), but
// the overlay now names the file, and stays until it's fixed or deleted.
//
// See PLAN.md → "A broken data file in alloy dev (issue #1608)".

var _ = Describe("alloy dev shows a broken data file (issue #1608)", func() {
	var root, base string

	write := func(rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}
	page := func(body string) string {
		return "---\ntitle: Home\nlayout: default\n---\n" + body + "\n"
	}
	get := func() string {
		resp, err := http.Get(base + "/")
		if err != nil {
			return ""
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}

	// Each spec starts alloy dev on a good site, waits until the watcher
	// has picked up an edit, then breaks data/team.yaml.
	BeforeEach(func() {
		binary, err := gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)

		root = GinkgoT().TempDir()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write("layouts/default.liquid", "<html><body>TEAM[{{ site.data.team.name }}]{{ content }}</body></html>")
		write("data/team.yaml", "name: one\n")
		write("plugins/p.js", "export default function(alloy) {}\n")
		write("content/index.md", page("start"))

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		base = fmt.Sprintf("http://localhost:%d", port)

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
		n := 0
		Eventually(func() string {
			n++
			write("content/index.md", page(fmt.Sprintf("ready %d", n)))
			return get()
		}, 20*time.Second, 500*time.Millisecond).Should(ContainSubstring("ready"))

		write("data/team.yaml", "name: [one\n")
		Eventually(get, 15*time.Second, 200*time.Millisecond).Should(ContainSubstring("team.yaml"),
			"the overlay must name the broken data file")
	})

	It("clears the error once the file is fixed, and uses the new data", func() {
		write("data/team.yaml", "name: two\n")
		Eventually(get, 15*time.Second, 200*time.Millisecond).ShouldNot(ContainSubstring("team.yaml"))

		// A data edit doesn't re-render an ordinary page by itself (issue
		// #1288, not planned), so edit the page to see the data.
		write("content/index.md", page("after the fix"))
		Eventually(get, 15*time.Second, 200*time.Millisecond).Should(And(
			ContainSubstring("TEAM[two]"),
			ContainSubstring("after the fix"),
		))
	})

	It("keeps the error while the file is broken, and renders edits with the last good data", func() {
		write("content/index.md", page("another edit"))
		Eventually(get, 15*time.Second, 200*time.Millisecond).Should(And(
			ContainSubstring("another edit"),
			ContainSubstring("TEAM[one]"),
		))
		Consistently(get, 2*time.Second, 200*time.Millisecond).Should(ContainSubstring("team.yaml"),
			"a rebuild for another file must not clear the error")
	})

	It("clears the error when the file is deleted", func() {
		Expect(os.Remove(filepath.Join(root, "data", "team.yaml"))).To(Succeed())
		Eventually(get, 15*time.Second, 200*time.Millisecond).Should(And(
			ContainSubstring("<html>"),
			Not(ContainSubstring("team.yaml")),
		))
	})

	It("shows a broken plugin and the broken data file together, until each is fixed", func() {
		write("plugins/p.js", "export default function(alloy) { throw new Error(\"plugin trouble\"); }\n")
		Eventually(get, 15*time.Second, 200*time.Millisecond).Should(And(
			ContainSubstring("plugin trouble"),
			ContainSubstring("team.yaml"),
		))

		write("data/team.yaml", "name: two\n")
		Eventually(get, 15*time.Second, 200*time.Millisecond).Should(And(
			ContainSubstring("plugin trouble"),
			Not(ContainSubstring("team.yaml")),
		))

		write("plugins/p.js", "export default function(alloy) {}\n")
		Eventually(get, 15*time.Second, 200*time.Millisecond).Should(And(
			ContainSubstring("TEAM[two]"),
			Not(ContainSubstring("plugin trouble")),
		))
	})

	It("lists the file in .alloy/build-errors.json, though the rebuild passed", func() {
		errors := func() string {
			b, _ := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
			return string(b)
		}
		Eventually(errors, 5*time.Second, 200*time.Millisecond).Should(And(
			MatchRegexp(`"stage": *"data"`),
			MatchRegexp(`"file": *"data/team.yaml"`),
		))

		write("data/team.yaml", "name: two\n")
		Eventually(errors, 15*time.Second, 200*time.Millisecond).Should(MatchRegexp(`"errors": *\[\]`))
	})
})
