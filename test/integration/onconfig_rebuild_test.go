package integration_test

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// ── onConfig starts from the site's own config on every rebuild (#1640) ──
// Each full rebuild gave onConfig the config that the build before it had
// already changed. A plugin that adds a passthrough added it a second time,
// so the rebuild failed with an output path conflict: alloy serve stopped at
// the first edit, and alloy dev showed the error after a plugin edit.
//
// See PLAN.md → "Every build starts from the site's own config (issue #1640)".

var _ = Describe("onConfig on a rebuild (issue #1640)", func() {
	// adds is a plugin that copies each folder to the path it's given.
	adds := func(entries string) string {
		return `export default function(alloy) {
  alloy.hook("onConfig", {}, (config) => {
    config.passthrough = [...(config.passthrough || []), ` + entries + `];
    return config;
  });
}
`
	}

	var (
		root, base string
		session    *gexec.Session
	)

	write := func(rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}
	page := func(body string) string {
		return "---\ntitle: Home\nlayout: default\n---\n" + body + "\n"
	}
	get := func(path string) string {
		if session.ExitCode() != -1 {
			StopTrying("alloy stopped:\n" + string(session.Out.Contents())).Now()
		}
		resp, err := http.Get(base + path)
		if err != nil {
			return err.Error()
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return fmt.Sprintf("%d %s", resp.StatusCode, b)
	}

	// edit writes a file until path has want. The watcher starts after the
	// address is printed, so the first write can be missed.
	edit := func(rel, body, path, want string) {
		GinkgoHelper()
		tries := 0
		Eventually(func() string {
			if tries%15 == 0 {
				write(rel, body)
			}
			tries++
			return get(path)
		}, 12*time.Second, 200*time.Millisecond).Should(ContainSubstring(want))
	}

	start := func(command string) {
		GinkgoHelper()
		binary, err := gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)

		root = GinkgoT().TempDir()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write("layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write("content/index.md", page("start"))
		write("vendor/lib.txt", "a library")
		write("fonts/font.txt", "a font")
		write("plugins/copy.js", adds(`{ from: "vendor", to: "vendor" }`))

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()

		out := gbytes.NewBuffer()
		cmd := exec.Command(binary, command, "--port", fmt.Sprint(port))
		cmd.Dir = root
		session, err = gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		address := regexp.MustCompile(`Serving at (http://localhost:\d+)`)
		Eventually(func() bool {
			m := address.FindSubmatch(out.Contents())
			if m != nil {
				base = string(m[1])
			}
			return m != nil
		}, 30*time.Second, 100*time.Millisecond).Should(BeTrue())
		Expect(get("/vendor/lib.txt")).To(Equal("200 a library"))
	}

	It("keeps alloy serve running after an edit", func() {
		start("serve")
		edit("content/index.md", page("one"), "/", "<p>one</p>")
		edit("content/index.md", page("two"), "/", "<p>two</p>")
		Expect(get("/vendor/lib.txt")).To(Equal("200 a library"))
	})

	It("rebuilds in alloy dev after a plugin edit", func() {
		start("dev")
		edit("plugins/copy.js", adds(`{ from: "vendor", to: "vendor" }, { from: "fonts", to: "fonts" }`),
			"/fonts/font.txt", "200 a font")
		Expect(get("/vendor/lib.txt")).To(Equal("200 a library"))
		edit("content/index.md", page("one"), "/", "<p>one</p>")
	})

	It("drops what an edited plugin no longer adds", func() {
		start("dev")
		edit("plugins/copy.js", adds(`{ from: "fonts", to: "fonts" }`), "/fonts/font.txt", "200 a font")
		Expect(get("/vendor/lib.txt")).To(HavePrefix("404"))
	})

	// The server read build.output only at startup, so it kept showing the
	// old folder.
	It("follows build.output when an edited plugin sets it, and when it stops", func() {
		start("dev")
		moves := `export default function(alloy) {
  alloy.hook("onConfig", {}, (config) => {
    config.build.output = "public";
    return config;
  });
}
`
		edit("plugins/copy.js", moves, "/vendor/lib.txt", "404")
		edit("content/index.md", page("in public"), "/", "<p>in public</p>")
		Expect(filepath.Join(root, "public", "index.html")).To(BeAnExistingFile())

		edit("plugins/copy.js", adds(`{ from: "fonts", to: "fonts" }`), "/fonts/font.txt", "200 a font")
		edit("content/index.md", page("back in _site"), "/", "<p>back in _site</p>")
	})
})
