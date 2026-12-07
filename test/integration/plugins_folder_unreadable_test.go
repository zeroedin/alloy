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

// ── An unreadable plugins folder fails the build (issue #1487) ──────────────
// When plugins/ existed but couldn't be read, Alloy treated it as having no
// plugins, logged a warning and built anyway, with exit 0: the site shipped
// without its plugins, in alloy build, serve and dev alike.
//
// The rule: an unreadable plugins folder fails the build, as a plugin that
// fails to load does (issue #1468). alloy build exits 1, alloy serve stops
// with exit 1, and alloy dev shows the error in its overlay until it's
// fixed. The error names the folder and the reason. A plugins folder that
// doesn't exist is still fine: the site has no plugins.
//
// This drives the real binary: exit codes, alloy serve and the alloy dev
// overlay belong to the commands.
//
// See PLAN.md → "Error Handling" → "A plugin that fails to load fails the
// build (issue #1468)".
var _ = Describe("An unreadable plugins folder (issue #1487)", func() {
	var binary string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
	})

	write := func(root, rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	// A plugin whose only effect is a hook: when it isn't loaded, nothing
	// else fails.
	const hookOK = `export default function(alloy) {
  alloy.hook("onPageRendered", {}, (page) => { page.html += "HOOKED"; return page; });
}
`

	newSite := func() string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", "---\ntitle: Home\n---\nhome\n")
		return root
	}

	// Each way makes plugins/ exist but fail to read, and gives the reason
	// the error must name.
	ways := []struct {
		name, reason string
		make         func(root string)
	}{
		{"is a file, not a folder", "not a directory", func(root string) {
			write(root, "plugins", "not a folder")
		}},
		{"is a symlink that loops", "too many levels of symbolic links", func(root string) {
			Expect(os.Symlink("plugins", filepath.Join(root, "plugins"))).To(Succeed())
		}},
		{"can't be read", "permission denied", func(root string) {
			if os.Geteuid() == 0 {
				Skip("root can read a folder with no read permission")
			}
			write(root, "plugins/myhook.js", hookOK)
			dir := filepath.Join(root, "plugins")
			Expect(os.Chmod(dir, 0o000)).To(Succeed())
			DeferCleanup(os.Chmod, dir, os.FileMode(0o755))
		}},
	}

	// build runs alloy build and returns its exit code and output.
	build := func(root string) (int, string) {
		GinkgoHelper()
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Expect(err).NotTo(HaveOccurred())
		Eventually(session, 60*time.Second).Should(gexec.Exit())
		return session.ExitCode(), string(session.Out.Contents()) + string(session.Err.Contents())
	}

	Describe("alloy build", func() {
		for _, w := range ways {
			w := w
			It("fails when plugins/ "+w.name+", naming the folder and the reason", func() {
				root := newSite()
				w.make(root)
				code, out := build(root)
				Expect(code).To(Equal(1), "an unreadable plugins folder fails the build:\n%s", out)
				Expect(out).To(ContainSubstring("plugins"), "the error names the folder")
				Expect(out).To(ContainSubstring(w.reason), "the error says why")
			})
		}

		It("builds a site with no plugins folder (guard)", func() {
			root := newSite()
			code, out := build(root)
			Expect(code).To(Equal(0), out)
		})

		It("builds a site with an empty plugins folder (guard)", func() {
			root := newSite()
			Expect(os.MkdirAll(filepath.Join(root, "plugins"), 0755)).To(Succeed())
			code, out := build(root)
			Expect(code).To(Equal(0), out)
		})
	})

	freePort := func() int {
		GinkgoHelper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		defer ln.Close()
		return ln.Addr().(*net.TCPAddr).Port
	}

	type running struct {
		base    string
		out     *gbytes.Buffer
		session *gexec.Session
	}

	// start runs alloy dev or alloy serve and returns once it serves, or once
	// it has exited.
	start := func(command, root string) running {
		GinkgoHelper()
		out := gbytes.NewBuffer()
		cmd := exec.Command(binary, command, "--port", fmt.Sprint(freePort()))
		cmd.Dir = root
		session, err := gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		serving := regexp.MustCompile(`Serving at http://localhost:(\d+)`)
		Eventually(func() bool {
			return serving.Match(out.Contents()) || session.ExitCode() != -1
		}, 30*time.Second, 100*time.Millisecond).Should(BeTrue())
		r := running{out: out, session: session}
		if m := serving.FindSubmatch(out.Contents()); m != nil {
			r.base = "http://localhost:" + string(m[1])
		}
		return r
	}

	get := func(url string) string {
		resp, err := http.Get(url)
		if err != nil {
			return ""
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}

	It("stops alloy serve with exit code 1", func() {
		root := newSite()
		write(root, "plugins", "not a folder")
		r := start("serve", root)
		Eventually(r.session, 30*time.Second).Should(gexec.Exit(1),
			"alloy serve stops on a build error:\n%s", r.out.Contents())
		Expect(string(r.out.Contents())).To(ContainSubstring("not a directory"))
	})

	It("shows in alloy dev's overlay until it's fixed", func() {
		overlay := `id="alloy-error-overlay"`
		root := newSite()
		write(root, "plugins", "not a folder")
		r := start("dev", root)
		Expect(r.base).NotTo(BeEmpty(), "alloy dev keeps running on a build error:\n%s", r.out.Contents())
		Eventually(func() string { return get(r.base + "/") }, 10*time.Second).Should(
			And(ContainSubstring(overlay), ContainSubstring("not a directory")),
			"an unreadable plugins folder shows in the overlay")

		// Fix it: plugins/ becomes a folder with a plugin. The next change
		// runs a full rebuild, which loads it.
		Expect(os.Remove(filepath.Join(root, "plugins"))).To(Succeed())
		write(root, "plugins/myhook.js", hookOK)
		n := 0
		Eventually(func() string {
			n++
			write(root, "content/index.md", fmt.Sprintf("---\ntitle: Home\n---\nhome %d\n", n))
			return get(r.base + "/")
		}, 30*time.Second, 500*time.Millisecond).Should(
			And(ContainSubstring("HOOKED"), Not(ContainSubstring(overlay))),
			"once the folder is fixed, the plugin loads and the overlay clears:\n%s", r.out.Contents())
	})
})
