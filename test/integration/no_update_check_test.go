package integration_test

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// ── --no-update-check turns the update check off for one run (issue #1552) ──
// alloy dev and alloy serve check GitHub for a newer release when the config
// sets updateCheck: true. --no-update-check turns that off for one run,
// whatever the config says: no request to GitHub, no update cache written,
// and no "Update available" line. It's a global flag, so every command
// takes it, but only dev and serve have a check for it to turn off.
// alloy version --check is an explicit check and still checks.
//
// The specs drive the real binary. XDG_CONFIG_HOME points the update cache
// at a temporary folder, and HTTPS_PROXY points at a local stand-in that
// records each attempt to reach GitHub and answers none, so no spec needs
// a network.
//
// See PLAN.md → "--no-update-check (issue #1552)".

var _ = Describe("--no-update-check turns the update check off for one run (issue #1552)", func() {
	const newer = "v999.0.0"

	var binary string

	BeforeEach(func() {
		var err error
		// A release version, so a newer one in the cache is an update.
		binary, err = gexec.Build("github.com/zeroedin/alloy",
			"-ldflags", "-X github.com/zeroedin/alloy/cmd.Version=0.12.1")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
	})

	write := func(path, body string) {
		GinkgoHelper()
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	// newSite makes a site whose config has the given updateCheck line
	// (empty for none).
	newSite := func(updateCheck string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(filepath.Join(root, "alloy.config.yaml"), "title: X\nbaseURL: http://localhost\n"+updateCheck)
		write(filepath.Join(root, "layouts/default.liquid"), "<html><body>{{ content }}</body></html>")
		write(filepath.Join(root, "content/index.md"), "---\ntitle: Home\nlayout: default\n---\nHome\n")
		return root
	}

	// newConfigHome makes an XDG config folder with an update cache that
	// names a newer release, checked at checkedAt.
	newConfigHome := func(checkedAt time.Time) (home, cacheFile string) {
		GinkgoHelper()
		home = GinkgoT().TempDir()
		cacheFile = filepath.Join(home, "alloy", "update-check.json")
		write(cacheFile, fmt.Sprintf(`{"latestVersion":%q,"checkedAt":%q}`, newer, checkedAt.UTC().Format(time.RFC3339)))
		return home, cacheFile
	}

	// proxy is a stand-in HTTPS proxy. It records the first line of each
	// request (for HTTPS, "CONNECT api.github.com:443 HTTP/1.1") and closes
	// the connection, so a check fails without reaching the network.
	type proxy struct {
		addr string
		mu   sync.Mutex
		seen []string
	}
	requests := func(p *proxy) []string {
		p.mu.Lock()
		defer p.mu.Unlock()
		return append([]string(nil), p.seen...)
	}
	startProxy := func() *proxy {
		GinkgoHelper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(ln.Close)
		p := &proxy{addr: "http://" + ln.Addr().String()}
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				line, _ := bufio.NewReader(conn).ReadString('\n')
				p.mu.Lock()
				p.seen = append(p.seen, strings.TrimSpace(line))
				p.mu.Unlock()
				conn.Close()
			}
		}()
		return p
	}

	freePort := func() int {
		GinkgoHelper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		defer ln.Close()
		return ln.Addr().(*net.TCPAddr).Port
	}

	env := func(home string, p *proxy) []string {
		e := append(os.Environ(), "XDG_CONFIG_HOME="+home, "NO_PROXY=", "no_proxy=")
		if p != nil {
			e = append(e, "HTTPS_PROXY="+p.addr, "https_proxy="+p.addr)
		}
		return e
	}

	// start runs alloy <command> with args in root until it prints its
	// address, and returns its output.
	start := func(command, root, home string, p *proxy, args ...string) *gbytes.Buffer {
		GinkgoHelper()
		out := gbytes.NewBuffer()
		cmd := exec.Command(binary, append([]string{command, "--port", fmt.Sprint(freePort())}, args...)...)
		cmd.Dir = root
		cmd.Env = env(home, p)
		session, err := gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`),
			fmt.Sprintf("alloy %s %s must start", command, strings.Join(args, " ")))
		return out
	}

	for _, command := range []string{"dev", "serve"} {
		command := command

		Context("alloy "+command, func() {
			It("prints no update line with updateCheck: true", func() {
				home, _ := newConfigHome(time.Now())
				out := start(command, newSite("updateCheck: true\n"), home, nil, "--no-update-check")

				Consistently(out, 2*time.Second).ShouldNot(gbytes.Say("Update available"),
					"--no-update-check overrides updateCheck: true for this run")
			})

			It("sends no request to GitHub and leaves the update cache alone", func() {
				home, cacheFile := newConfigHome(time.Now().Add(-48 * time.Hour))
				before, err := os.ReadFile(cacheFile)
				Expect(err).NotTo(HaveOccurred())
				p := startProxy()
				start(command, newSite("updateCheck: true\n"), home, p, "--no-update-check")

				Consistently(func() []string { return requests(p) }, 3*time.Second).Should(BeEmpty(),
					"with --no-update-check, a stale cache must not start a check")
				after, err := os.ReadFile(cacheFile)
				Expect(err).NotTo(HaveOccurred())
				Expect(string(after)).To(Equal(string(before)), "the update cache must not be written")
			})

			It("takes the flag when the config doesn't turn the check on", func() {
				home, _ := newConfigHome(time.Now())
				out := start(command, newSite(""), home, nil, "--no-update-check")

				Consistently(out, 2*time.Second).ShouldNot(gbytes.Say("Update available"))
			})

			// Guards: without the flag, updateCheck: true still checks.
			It("still prints the update line without the flag", func() {
				home, _ := newConfigHome(time.Now())
				out := start(command, newSite("updateCheck: true\n"), home, nil)

				Eventually(out, 5*time.Second).Should(gbytes.Say("Update available: 0.12.1 → "+newer),
					"with a fresh cache that names a newer release, the line prints at startup")
			})

			It("still checks GitHub without the flag when the cache is stale", func() {
				home, _ := newConfigHome(time.Now().Add(-48 * time.Hour))
				p := startProxy()
				start(command, newSite("updateCheck: true\n"), home, p)

				Eventually(func() []string { return requests(p) }, 10*time.Second).Should(
					ContainElement(ContainSubstring("api.github.com")),
					"a stale cache starts a check against the GitHub API")
			})
		})
	}

	Context("on the other commands", func() {
		It("alloy build takes the flag and builds", func() {
			home, _ := newConfigHome(time.Now())
			root := newSite("updateCheck: true\n")
			cmd := exec.Command(binary, "build", "--no-update-check")
			cmd.Dir = root
			cmd.Env = env(home, nil)
			out, err := cmd.CombinedOutput()

			Expect(err).NotTo(HaveOccurred(), "alloy build --no-update-check must succeed:\n%s", out)
			Expect(filepath.Join(root, "_site", "index.html")).To(BeAnExistingFile())
		})

		It("alloy init takes the flag", func() {
			home, _ := newConfigHome(time.Now())
			dir := GinkgoT().TempDir()
			cmd := exec.Command(binary, "init", "site", "--no-update-check")
			cmd.Dir = dir
			cmd.Env = env(home, nil)
			out, err := cmd.CombinedOutput()

			Expect(err).NotTo(HaveOccurred(), "alloy init --no-update-check must succeed:\n%s", out)
			Expect(filepath.Join(dir, "site", "alloy.config.yaml")).To(BeAnExistingFile())
		})

		It("alloy version --check still checks", func() {
			home, _ := newConfigHome(time.Now())
			p := startProxy()
			cmd := exec.Command(binary, "version", "--check", "--no-update-check")
			cmd.Env = env(home, p)
			session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
			Expect(err).NotTo(HaveOccurred())
			Eventually(session, 20*time.Second).Should(gexec.Exit())

			Expect(requests(p)).To(ContainElement(ContainSubstring("api.github.com")),
				"alloy version --check is an explicit check: --no-update-check doesn't stop it")
		})
	})
})
