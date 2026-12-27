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

// ── A site folder that appears while the server runs (issue #1691) ──────
// alloy dev and alloy serve watched only the folders that were there at
// startup. A data/ or static/ folder created later did nothing until a
// restart, and neither did edits in a content/ folder that was moved away
// and back.
//
// See PLAN.md → "Site folders that appear while the server runs (issue
// #1691)".

var _ = Describe("A site folder that appears while the server runs (issue #1691)", func() {
	var binary, root, base string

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

	get := func(path string) string {
		resp, err := http.Get(base + path)
		if err != nil {
			return ""
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}

	// start runs command until its watcher reports changes. "Serving at"
	// prints before the watcher has registered its folders, so this writes a
	// page until its change is served.
	start := func(command string) {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write("layouts/default.liquid", "<html><body>{{ content }} team=[{{ site.data.team.lead }}]</body></html>")
		write("content/index.md", "---\ntitle: Home\n---\nfirst\n")

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		base = fmt.Sprintf("http://localhost:%d", port)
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
		Eventually(func() string {
			write("content/index.md", "---\ntitle: Home\n---\nwatched\n")
			return get("/")
		}, 15*time.Second, 250*time.Millisecond).Should(ContainSubstring("watched"))
	}

	// home returns the page. In alloy dev it edits the page first, since a
	// changed data file alone doesn't render it again (issue #1288). In alloy
	// serve it must not: any edit there rebuilds the whole site.
	edits := 0
	home := func(command string) string {
		GinkgoHelper()
		if command == "dev" {
			edits++
			write("content/index.md", fmt.Sprintf("---\ntitle: Home\n---\nedit %d\n", edits))
		}
		return get("/")
	}

	for _, command := range []string{"dev", "serve"} {
		It("uses a data folder created later, and edits in it ("+command+")", func() {
			start(command)

			write("data/team.yaml", "lead: Ada\n")
			Eventually(home, 10*time.Second, 250*time.Millisecond).WithArguments(command).Should(ContainSubstring("team=[Ada]"))

			write("data/team.yaml", "lead: Grace\n")
			Eventually(home, 10*time.Second, 250*time.Millisecond).WithArguments(command).Should(ContainSubstring("team=[Grace]"))
		})

		It("copies a static folder created later, and edits in it ("+command+")", func() {
			start(command)

			write("static/css/site.css", "one")
			Eventually(get, 10*time.Second).WithArguments("/css/site.css").Should(Equal("one"))

			write("static/css/site.css", "two")
			Eventually(get, 10*time.Second).WithArguments("/css/site.css").Should(Equal("two"))
		})
	}

	It("builds the site again when the content folder is back (dev)", func() {
		start("dev")

		content, away := filepath.Join(root, "content"), filepath.Join(root, "away")
		Expect(os.Rename(content, away)).To(Succeed())
		Eventually(get, 10*time.Second).WithArguments("/").Should(ContainSubstring("alloy-error-overlay"))

		Expect(os.Rename(away, content)).To(Succeed())
		Eventually(get, 10*time.Second).WithArguments("/").ShouldNot(ContainSubstring("alloy-error-overlay"))

		write("content/index.md", "---\ntitle: Home\n---\nafter\n")
		Eventually(get, 10*time.Second).WithArguments("/").Should(ContainSubstring("after"))
	})
})
