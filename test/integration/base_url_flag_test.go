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

// ── --base-url overrides baseURL for one run (issue #1555) ──────────────
// One site is often built for more than one address: production, staging,
// a branch preview, a phone on the local network. --base-url replaces the
// config's baseURL for one run of alloy build, alloy dev or alloy serve:
// site.baseURL, the url and absolute_url filters, the sitemap, and the
// config plugins see in onConfig. The value follows the config key's rules.
// The config file isn't changed, and it still needs a valid baseURL of its
// own: the option only overrides it.
//
// See PLAN.md → "--base-url (issue #1555)".

var _ = Describe("--base-url overrides baseURL for one run (issue #1555)", func() {
	const (
		configURL = "https://www.example.com"
		override  = "https://staging.example.com"
		layout    = `<html><body><p id="site">{{ site.baseURL }}</p><p id="abs">{{ "/about/" | absolute_url }}</p><p id="rel">{{ "/about/" | url }}</p>{{ content }}</body></html>`
	)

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

	read := func(root, rel string) string {
		GinkgoHelper()
		b, err := os.ReadFile(filepath.Join(root, rel))
		Expect(err).NotTo(HaveOccurred())
		return string(b)
	}

	// newSite makes a site whose config has the given baseURL line (empty
	// for none).
	newSite := func(baseURLLine string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\n"+baseURLLine)
		write(root, "layouts/default.liquid", layout)
		write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\nHome\n")
		write(root, "content/about.md", "---\ntitle: About\nlayout: default\n---\nAbout\n")
		return root
	}

	build := func(root string, args ...string) (string, error) {
		cmd := exec.Command(binary, append([]string{"build"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	freePort := func() int {
		GinkgoHelper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		defer ln.Close()
		return ln.Addr().(*net.TCPAddr).Port
	}

	// serveAndGet runs alloy <command> in root with args, and returns the
	// home page it serves.
	serveAndGet := func(command, root string, args ...string) string {
		GinkgoHelper()
		out := gbytes.NewBuffer()
		cmd := exec.Command(binary, append([]string{command, "--port", fmt.Sprint(freePort())}, args...)...)
		cmd.Dir = root
		session, err := gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`),
			fmt.Sprintf("alloy %s must start", command))
		port := regexp.MustCompile(`Serving at http://localhost:(\d+)`).FindSubmatch(out.Contents())[1]
		resp, err := http.Get("http://localhost:" + string(port) + "/")
		Expect(err).NotTo(HaveOccurred())
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		Expect(err).NotTo(HaveOccurred())
		return string(body)
	}

	Context("alloy build", func() {
		It("uses the option for site.baseURL, absolute_url and the sitemap", func() {
			root := newSite("baseURL: " + configURL + "\n")
			out, err := build(root, "--base-url", override)
			Expect(err).NotTo(HaveOccurred(), out)

			page := read(root, "_site/index.html")
			Expect(page).To(ContainSubstring(`<p id="site">` + override + `</p>`))
			Expect(page).To(ContainSubstring(`<p id="abs">` + override + `/about/</p>`))
			Expect(page).NotTo(ContainSubstring("www.example.com"),
				"nothing on the page may use the config's baseURL")

			sitemap := read(root, "_site/sitemap.xml")
			Expect(sitemap).To(ContainSubstring("<loc>" + override + "/about/</loc>"))
			Expect(sitemap).NotTo(ContainSubstring("www.example.com"))
		})

		It("builds the same site as a config with that baseURL, path included", func() {
			const withPath = "https://example.com/blog"
			viaOption := newSite("baseURL: " + configURL + "\n")
			out, err := build(viaOption, "--base-url", withPath)
			Expect(err).NotTo(HaveOccurred(), out)
			viaConfig := newSite("baseURL: " + withPath + "\n")
			out, err = build(viaConfig)
			Expect(err).NotTo(HaveOccurred(), out)

			for _, f := range []string{"_site/index.html", "_site/about/index.html", "_site/sitemap.xml"} {
				Expect(read(viaOption, f)).To(Equal(read(viaConfig, f)),
					"%s: --base-url %s must build exactly what baseURL: %s does", f, withPath, withPath)
			}
			Expect(read(viaOption, "_site/index.html")).To(ContainSubstring(withPath+"/about/"),
				"absolute_url must keep the path")
		})

		It("leaves the config file as it was", func() {
			root := newSite("baseURL: " + configURL + "\n")
			before := read(root, "alloy.config.yaml")
			out, err := build(root, "--base-url", override)
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(read(root, "alloy.config.yaml")).To(Equal(before))
		})

		It("gives plugins the option's value in onConfig", func() {
			root := newSite("baseURL: " + configURL + "\n")
			write(root, "plugins/seen-base-url.js", `let seen = "";
export default function(alloy) {
  alloy.hook('onConfig', {}, (config) => { seen = config.baseURL; return config; });
  alloy.filter('seenBaseURL', () => seen);
}`)
			write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\n<p id=\"plugin\">{{ \"\" | seenBaseURL }}</p>\n")
			out, err := build(root, "--base-url", override)
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(read(root, "_site/index.html")).To(ContainSubstring(`<p id="plugin">`+override+`</p>`),
				"the option is the site's address for this run, so onConfig gets it")
		})

		It("stops with an error that names the option and the value", func() {
			root := newSite("baseURL: " + configURL + "\n")
			out, err := build(root, "--base-url", "staging.example.com")

			Expect(err).To(HaveOccurred(), "a value without http:// or https:// must fail, as it does in the config")
			Expect(out).To(ContainSubstring("--base-url"))
			Expect(out).To(ContainSubstring("staging.example.com"))
			Expect(filepath.Join(root, "_site", "index.html")).NotTo(BeAnExistingFile())
		})

		It("still needs a baseURL in the config", func() {
			root := newSite("")
			out, err := build(root, "--base-url", override)

			Expect(err).To(HaveOccurred(), "the option overrides baseURL, it doesn't stand in for a missing one")
			Expect(out).To(ContainSubstring("baseURL must not be empty"))
		})

		// Guard: without the option, nothing changes.
		It("uses the config's baseURL without the option", func() {
			root := newSite("baseURL: " + configURL + "\n")
			out, err := build(root)
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(read(root, "_site/index.html")).To(ContainSubstring(`<p id="site">` + configURL + `</p>`))
		})
	})

	for _, command := range []string{"dev", "serve"} {
		command := command

		It("alloy "+command+" uses the option", func() {
			const lan = "http://192.168.1.20:3000"
			page := serveAndGet(command, newSite("baseURL: "+configURL+"\n"), "--base-url", lan)

			Expect(page).To(ContainSubstring(`<p id="site">` + lan + `</p>`))
			Expect(page).To(ContainSubstring(`<p id="abs">`+lan+`/about/</p>`),
				"following a full link from the dev server must stay on the given address")
		})
	}
})
