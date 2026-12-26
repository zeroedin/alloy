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

// ── alloy dev keeps what onAfterValidation adds (issue #1681) ───────────
// A full build runs onDataFetched and onAfterValidation, and each can change
// site.data. When a data file changed, alloy dev loaded the data again and
// ran only onDataFetched, so what onAfterValidation had added was gone until
// the next full rebuild.
//
// See PLAN.md → "Data from onAfterValidation in alloy dev (issue #1681)".

var _ = Describe("alloy dev keeps what onAfterValidation adds (issue #1681)", func() {
	var root, base string

	write := func(rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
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

	// edit changes data/team.yaml and the page until the page shows the data
	// of the edit: a data edit alone doesn't build an ordinary page, and an
	// edit made before the watcher starts isn't seen.
	edit := func(name string) string {
		GinkgoHelper()
		n := 0
		Eventually(func() string {
			n++
			write("data/team.yaml", fmt.Sprintf("name: %s\nedit: %d\n", name, n))
			write("content/index.md", fmt.Sprintf("---\ntitle: Home\n---\n%s %d\n", name, n))
			time.Sleep(500 * time.Millisecond)
			return get()
		}, 30*time.Second).Should(ContainSubstring("TEAM[" + name + "]"))
		return get()
	}

	start := func(plugin string) {
		GinkgoHelper()
		binary, err := gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)

		root = GinkgoT().TempDir()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write("layouts/default.liquid",
			"<html><body>TEAM[{{ site.data.team.name }}] ADDED[{{ site.data.added.team }}]{{ content }}</body></html>")
		write("data/team.yaml", "name: one\n")
		write("plugins/p.js", plugin)
		write("content/index.md", "---\ntitle: Home\n---\nstart\n")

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
	}

	It("runs the hook again on the new data after a data file changes", func() {
		start(`export default function (alloy) {
  alloy.hook("onAfterValidation", {}, ({ cascade }) => ({
    cascade: { added: { team: "hook " + cascade.team.name } },
  }));
}
`)
		Expect(get()).To(ContainSubstring("TEAM[one] ADDED[hook one]"))
		Expect(edit("two")).To(ContainSubstring("ADDED[hook two]"))
		Expect(edit("three")).To(ContainSubstring("ADDED[hook three]"))
	})

	It("runs it after onDataFetched, as a full build does", func() {
		start(`export default function (alloy) {
  alloy.hook("onDataFetched", {}, (data) => ({ ...data, fetched: { team: "fetched " + data.team.name } }));
  alloy.hook("onAfterValidation", {}, ({ cascade }) => ({
    cascade: { added: { team: "hook " + cascade.fetched.team } },
  }));
}
`)
		Expect(get()).To(ContainSubstring("ADDED[hook fetched one]"))
		Expect(edit("two")).To(ContainSubstring("ADDED[hook fetched two]"))
	})

	It("gives the hook the site's output paths", func() {
		start(`export default function (alloy) {
  alloy.hook("onAfterValidation", {}, ({ outputPaths }) => ({
    cascade: { added: { team: outputPaths.join(",") } },
  }));
}
`)
		Expect(get()).To(ContainSubstring("ADDED[index.html,sitemap.xml]"))
		Expect(edit("two")).To(ContainSubstring("ADDED[index.html"))
	})
})
