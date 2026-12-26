package integration_test

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── "Serving at" means that changes are seen (issue #1715) ───────────────
// alloy dev and alloy serve printed it before they watched the files, so a
// change right after it was missed. Both specs make that gap long enough to
// hit every time: alloy dev with a slow onDevServerStart hook, which ran in
// it, and alloy serve with a lot of folders to watch.
//
// See PLAN.md → "Serving at" means that changes are seen (issue #1715).

var _ = Describe("Serving at means that changes are seen (issue #1715)", func() {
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

	// start runs command, and calls change as soon as it says "Serving at".
	// It returns a function that gets a path from the server.
	start := func(command string, change func()) func(string) string {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write("layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write("content/index.md", "---\ntitle: Home\n---\nbefore\n")

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()

		cmd := exec.Command(binary, command, "--port", fmt.Sprint(port))
		cmd.Dir = root
		stdout, err := cmd.StdoutPipe()
		Expect(err).NotTo(HaveOccurred())
		Expect(cmd.Start()).To(Succeed())
		done := make(chan struct{})
		DeferCleanup(func() {
			cmd.Process.Signal(os.Interrupt)
			Eventually(done, 10*time.Second).Should(BeClosed())
			cmd.Wait()
		})
		serving := make(chan struct{})
		go func() {
			defer close(done)
			for lines := bufio.NewScanner(stdout); lines.Scan(); {
				if strings.Contains(lines.Text(), "Serving at http://localhost:") {
					close(serving)
				}
			}
		}()
		Eventually(serving, 30*time.Second, time.Millisecond).Should(BeClosed())
		change()

		return func(path string) string {
			resp, err := http.Get(fmt.Sprintf("http://localhost:%d%s", port, path))
			if err != nil {
				return ""
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			return string(b)
		}
	}

	It("sees an edit right after it in alloy dev", func() {
		write("plugins/slow.js", `export default function (alloy) {
  alloy.hook("onDevServerStart", {}, () => {
    for (const end = Date.now() + 1000; Date.now() < end; );
  });
}
`)
		get := start("dev", func() {
			write("content/index.md", "---\ntitle: Home\n---\nafter\n")
		})
		Eventually(get, 10*time.Second).WithArguments("/").Should(ContainSubstring("after"))
	})

	It("sees an edit right after it in alloy serve", func() {
		for i := range 3000 {
			Expect(os.MkdirAll(filepath.Join(root, "static", fmt.Sprintf("d%04d", i)), 0755)).To(Succeed())
		}
		write("static/z/file.txt", "before")
		get := start("serve", func() {
			write("static/z/file.txt", "after")
		})
		Eventually(get, 10*time.Second).WithArguments("/z/file.txt").Should(Equal("after"))
	})
})
