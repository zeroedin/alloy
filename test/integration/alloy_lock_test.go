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

// ── alloy.lock records the Alloy version that built the site (issue #1549) ──
// alloy.lock sits at the project root, next to the config file, and is meant
// to be committed. It records the Alloy version that built the site:
//
//	alloy: 0.13.0
//
//   - No alloy.lock: alloy build writes it with the running version.
//   - The same version: everything works as before.
//   - A different version, older or newer: alloy build, alloy dev and alloy
//     serve stop before building, naming both versions and --update-lock.
//     Nothing is written to the output, and the lock isn't changed.
//   - --update-lock records the running version, whatever the lock says,
//     and goes ahead.
//   - A version that isn't a release number, such as a build from source,
//     skips the check with a warning and doesn't write the file.
//
// An Alloy from before this feature doesn't read alloy.lock at all.
//
// See PLAN.md → "alloy.lock (issue #1549)".

var _ = Describe("alloy.lock records the Alloy version that built the site (issue #1549)", func() {
	// alloyAt builds the binary with the given version, as a release does.
	alloyAt := func(version string) string {
		GinkgoHelper()
		bin, err := gexec.Build("github.com/zeroedin/alloy", "-ldflags", "-X github.com/zeroedin/alloy/cmd.Version="+version)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
		return bin
	}

	write := func(root, rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	// newSite makes a site, with an alloy.lock naming lock unless it's empty.
	newSite := func(lock string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\nHome\n")
		if lock != "" {
			write(root, "alloy.lock", "alloy: "+lock+"\n")
		}
		return root
	}

	lockOf := func(root string) string {
		b, err := os.ReadFile(filepath.Join(root, "alloy.lock"))
		if err != nil {
			return ""
		}
		return string(b)
	}

	run := func(bin, root string, args ...string) (string, error) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = root
		cmd.Stdin = nil // no terminal
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	Context("alloy build", func() {
		It("writes alloy.lock with its version when there's none", func() {
			root := newSite("")
			out, err := run(alloyAt("0.13.0"), root, "build")
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(lockOf(root)).To(MatchRegexp(`(?m)^alloy: 0\.13\.0$`), "next to the config file")
		})

		It("builds as before with the same version", func() {
			root := newSite("0.13.0")
			before := lockOf(root)
			out, err := run(alloyAt("0.13.0"), root, "build")
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(lockOf(root)).To(Equal(before))
			Expect(filepath.Join(root, "_site", "index.html")).To(BeAnExistingFile())
		})

		It("stops on a newer Alloy, naming both versions and --update-lock", func() {
			root := newSite("0.12.1")
			out, err := run(alloyAt("0.13.0"), root, "build")

			Expect(err).To(HaveOccurred(), "a different version stops the build, with no prompt:\n%s", out)
			Expect(out).To(ContainSubstring("0.12.1"))
			Expect(out).To(ContainSubstring("0.13.0"))
			Expect(out).To(ContainSubstring("--update-lock"))
			Expect(lockOf(root)).To(Equal("alloy: 0.12.1\n"), "the lock isn't changed")
			Expect(filepath.Join(root, "_site")).NotTo(BeADirectory(), "nothing is built")
		})

		It("stops on an older Alloy, leaving the last output in place", func() {
			root := newSite("0.13.0")
			write(root, "_site/index.html", "last good build")
			out, err := run(alloyAt("0.12.1"), root, "build")

			Expect(err).To(HaveOccurred(), out)
			Expect(out).To(ContainSubstring("0.13.0"))
			Expect(out).To(ContainSubstring("0.12.1"))
			b, _ := os.ReadFile(filepath.Join(root, "_site", "index.html"))
			Expect(string(b)).To(Equal("last good build"), "the output isn't touched")
		})

		It("treats a pre-release as a different version", func() {
			root := newSite("0.13.0")
			out, err := run(alloyAt("0.13.0-rc1"), root, "build")

			Expect(err).To(HaveOccurred(), out)
		})

		It("records a newer version with --update-lock and builds", func() {
			root := newSite("0.12.1")
			out, err := run(alloyAt("0.13.0"), root, "build", "--update-lock")
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(lockOf(root)).To(MatchRegexp(`(?m)^alloy: 0\.13\.0$`))
			Expect(filepath.Join(root, "_site", "index.html")).To(BeAnExistingFile())
		})

		It("records an older version with --update-lock and builds", func() {
			root := newSite("0.13.0")
			out, err := run(alloyAt("0.12.1"), root, "build", "--update-lock")
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(lockOf(root)).To(MatchRegexp(`(?m)^alloy: 0\.12\.1$`), "the lock records what built the site")
		})

		It("doesn't write alloy.lock when the build fails", func() {
			root := newSite("")
			write(root, "content/index.md", "---\ntitle: Home\nlayout: nonexistent\n---\nHome\n")
			out, err := run(alloyAt("0.13.0"), root, "build")

			Expect(err).To(HaveOccurred(), out)
			Expect(filepath.Join(root, "alloy.lock")).NotTo(BeAnExistingFile())
		})

		It("skips the check for a version that isn't a release number", func() {
			root := newSite("0.13.0")
			out, err := run(alloyAt("dev"), root, "build")

			Expect(err).NotTo(HaveOccurred(), out)
			Expect(out).To(MatchRegexp(`(?i)warning.*alloy\.lock`))
			Expect(lockOf(root)).To(Equal("alloy: 0.13.0\n"), "it doesn't write the file")
		})
	})

	for _, command := range []string{"dev", "serve"} {
		command := command

		Context("alloy "+command, func() {
			freePort := func() string {
				GinkgoHelper()
				ln, err := net.Listen("tcp", "127.0.0.1:0")
				Expect(err).NotTo(HaveOccurred())
				defer ln.Close()
				return fmt.Sprint(ln.Addr().(*net.TCPAddr).Port)
			}

			start := func(bin, root string, args ...string) (*gbytes.Buffer, *gexec.Session) {
				GinkgoHelper()
				out := gbytes.NewBuffer()
				cmd := exec.Command(bin, append([]string{command, "--port", freePort()}, args...)...)
				cmd.Dir = root
				session, err := gexec.Start(cmd, out, out)
				Expect(err).NotTo(HaveOccurred())
				DeferCleanup(func() {
					session.Interrupt()
					Eventually(session, 10*time.Second).Should(gexec.Exit())
				})
				return out, session
			}

			It("stops at startup on a different version", func() {
				root := newSite("0.12.1")
				out, session := start(alloyAt("0.13.0"), root)

				Eventually(session, 30*time.Second).Should(gexec.Exit(1))
				Expect(string(out.Contents())).To(ContainSubstring("--update-lock"))
				Expect(lockOf(root)).To(Equal("alloy: 0.12.1\n"))
			})

			It("records the running version with --update-lock", func() {
				root := newSite("0.12.1")
				out, _ := start(alloyAt("0.13.0"), root, "--update-lock")

				Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
				Expect(lockOf(root)).To(MatchRegexp(`(?m)^alloy: 0\.13\.0$`))
			})

			It("doesn't write alloy.lock when there's none", func() {
				root := newSite("")
				out, _ := start(alloyAt("0.13.0"), root)

				Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
				Expect(filepath.Join(root, "alloy.lock")).NotTo(BeAnExistingFile(), "only alloy build writes a missing lock")
			})
		})
	}
})
