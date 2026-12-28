package integration_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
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

// ── Headers on rest and graphql sources, from environment variables (issue #1559) ──
// A rest or graphql source can send request headers. `${NAME}` in a value
// is replaced with that environment variable when the request is made, and
// `$${` writes a literal `${`. The config holds only the name, and the value
// never shows in errors, warnings, --verbose output or the fetch cache.
//
// A missing or empty variable stops alloy build and alloy serve, naming the
// source, the header and the variable. alloy dev warns instead and leaves
// that source's data empty. A failed fetch stops the build (issue #1576), a
// 401 included. A header with a variable is never sent to a plain http://
// address other than localhost, and all of a source's headers are dropped on
// a redirect to another host or port. Plugins see `${NAME}` in onConfig,
// never the value.
//
// After a build or a recopied file, Alloy checks the output for the value of
// each variable named in headers, if it's at least 8 characters long. A
// match fails the build, naming the file and the variable, not the value.
//
// See PLAN.md → "Source headers from environment variables (issue #1559)".

// headerServer answers like a JSON API and records the headers it got.
type headerServer struct {
	*httptest.Server
	mu   sync.Mutex
	seen map[string][]http.Header // by path
}

func newHeaderServer(handle func(w http.ResponseWriter, r *http.Request)) *headerServer {
	s := &headerServer{seen: map[string][]http.Header{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		got := r.Header.Clone()
		got.Set("Host", r.Host) // net/http takes it out of the headers
		s.seen[r.URL.Path] = append(s.seen[r.URL.Path], got)
		s.mu.Unlock()
		handle(w, r)
	}))
	return s
}

func (s *headerServer) headers(path string) []http.Header {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]http.Header(nil), s.seen[path]...)
}

var _ = Describe("Headers on rest and graphql sources, from environment variables (issue #1559)", func() {
	const secret = "abc123-secret-value"

	var (
		binary string
		api    *headerServer
	)

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)

		api = newHeaderServer(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/echo.json": // a service that sends the key back
				json.NewEncoder(w).Encode(map[string]string{"echo": r.Header.Get("X-Api-Key")})
			case "/echo-number.json": // a service that sends the key back as a number
				fmt.Fprintf(w, `{"echo": %s}`, r.Header.Get("X-Api-Key"))
			case "/refused.json":
				w.WriteHeader(http.StatusUnauthorized)
			case "/broken.json":
				w.WriteHeader(http.StatusInternalServerError)
			case "/graphql-error": // a service that repeats the key in its message
				json.NewEncoder(w).Encode(map[string]interface{}{"errors": []map[string]string{
					{"message": r.Header.Get("X-Api-Key") + " isn't a valid key"}}})
			case "/graphql":
				json.NewEncoder(w).Encode(map[string]interface{}{"data": map[string]string{"q": "ok"}})
			default:
				json.NewEncoder(w).Encode(map[string]string{"t": "ok"})
			}
		})
		DeferCleanup(api.Close)
	})

	write := func(root, rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	newSite := func(sources, body string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\nsources:\n"+sources)
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\n"+body+"\n")
		return root
	}

	// rest is a rest source at url with headers (name: value, as written).
	rest := func(name, url string, headers map[string]string, extra string) string {
		s := fmt.Sprintf("  %s:\n    type: rest\n    url: %q\n", name, url)
		if len(headers) > 0 {
			s += "    headers:\n"
			for k, v := range headers {
				s += fmt.Sprintf("      %s: %q\n", k, v)
			}
		}
		return s + extra
	}

	// env is the environment with the test's variables set; a value of ""
	// sets the variable empty, and a nil map adds none.
	env := func(vars map[string]string) []string {
		var e []string
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "ALLOY_TEST_") {
				e = append(e, kv)
			}
		}
		for k, v := range vars {
			e = append(e, k+"="+v)
		}
		return e
	}

	build := func(root string, vars map[string]string, args ...string) (string, error) {
		cmd := exec.Command(binary, append([]string{"build"}, args...)...)
		cmd.Dir = root
		cmd.Env = env(vars)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	key := map[string]string{"ALLOY_TEST_KEY": secret}

	// startServer runs alloy dev or alloy serve in root with vars set.
	startServer := func(root string, vars map[string]string, args ...string) (*gbytes.Buffer, *gexec.Session, string) {
		GinkgoHelper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		out := gbytes.NewBuffer()
		cmd := exec.Command(binary, append(args, "--port", fmt.Sprint(port))...)
		cmd.Dir = root
		cmd.Env = env(vars)
		session, err := gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		return out, session, fmt.Sprintf("http://localhost:%d/", port)
	}

	get := func(url string) string {
		GinkgoHelper()
		resp, err := http.Get(url)
		Expect(err).NotTo(HaveOccurred())
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		Expect(err).NotTo(HaveOccurred())
		return string(body)
	}

	Context("sending headers", func() {
		It("sends a rest source's headers, with the variable's value", func() {
			root := newSite(rest("weather", api.URL+"/w.json",
				map[string]string{"Authorization": "Bearer ${ALLOY_TEST_KEY}", "X-Plain": "fixed"}, ""), "Home")
			out, err := build(root, key)
			Expect(err).NotTo(HaveOccurred(), out)

			got := api.headers("/w.json")
			Expect(got).To(HaveLen(1))
			Expect(got[0].Get("Authorization")).To(Equal("Bearer " + secret))
			Expect(got[0].Get("X-Plain")).To(Equal("fixed"))
		})

		It("sends a graphql source's headers", func() {
			root := newSite(fmt.Sprintf("  gq:\n    type: graphql\n    endpoint: %q\n    query: \"{ q }\"\n    headers:\n      X-Api-Key: \"${ALLOY_TEST_KEY}\"\n",
				api.URL+"/graphql"), "Home")
			out, err := build(root, key)
			Expect(err).NotTo(HaveOccurred(), out)

			got := api.headers("/graphql")
			Expect(got).To(HaveLen(1))
			Expect(got[0].Get("X-Api-Key")).To(Equal(secret))
		})

		It("writes a literal ${ with $${", func() {
			root := newSite(rest("weather", api.URL+"/w.json", map[string]string{"X-Template": "a$${b}"}, ""), "Home")
			out, err := build(root, nil)
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(api.headers("/w.json")[0].Get("X-Template")).To(Equal("a${b}"))
		})

		dropsOnRedirect := func(host string) {
			GinkgoHelper()
			port := api.Listener.Addr().(*net.TCPAddr).Port
			mover := newHeaderServer(http.RedirectHandler(fmt.Sprintf("http://%s:%d/w.json", host, port), http.StatusFound).ServeHTTP)
			DeferCleanup(mover.Close)
			root := newSite(rest("weather", mover.URL+"/moved.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""), "Home")
			out, err := build(root, key)
			Expect(err).NotTo(HaveOccurred(), out)

			first := mover.headers("/moved.json")
			Expect(first).To(HaveLen(1))
			Expect(first[0].Get("X-Api-Key")).To(Equal(secret), "the first host gets the key")
			got := api.headers("/w.json")
			Expect(got).To(HaveLen(1), "the redirect is followed")
			Expect(got[0].Get("X-Api-Key")).To(BeEmpty(), "the key mustn't follow the request to another host")
		}

		It("drops the headers on a redirect to another host", func() {
			// The mover is at 127.0.0.1, another host to an HTTP client.
			dropsOnRedirect("localhost")
		})

		It("drops the headers on a redirect to another port of the same host", func() {
			dropsOnRedirect("127.0.0.1")
		})

		// Go's client keeps a Host header on some redirects and not on others.
		It("keeps a Host header only on a redirect to the same host", func() {
			port := api.Listener.Addr().(*net.TCPAddr).Port
			fetched := func(location string) http.Header {
				GinkgoHelper()
				mover := newHeaderServer(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/moved.json" {
						http.Redirect(w, r, location, http.StatusFound)
						return
					}
					fmt.Fprint(w, `{"t": "ok"}`)
				})
				DeferCleanup(mover.Close)
				root := newSite(rest("weather", mover.URL+"/moved.json", map[string]string{"Host": "tenant.example"}, ""), "Home")
				out, err := build(root, nil)
				Expect(err).NotTo(HaveOccurred(), out)
				Expect(mover.headers("/moved.json")[0].Get("Host")).To(Equal("tenant.example"))
				got := append(mover.headers("/w.json"), api.headers("/w.json")...)
				Expect(got).To(HaveLen(1), "the redirect is followed")
				return got[0]
			}

			Expect(fetched("/w.json").Get("Host")).To(Equal("tenant.example"))
			Expect(fetched(fmt.Sprintf("//localhost:%d/w.json", port)).Get("Host")).To(Equal(fmt.Sprintf("localhost:%d", port)))
		})

		It("refuses to send a variable to a plain http address", func() {
			root := newSite(rest("weather", "http://api.example.invalid/w.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""), "Home")
			out, err := build(root, key)

			Expect(err).To(HaveOccurred(), "a key must not travel unencrypted")
			Expect(out).To(ContainSubstring("weather"))
			Expect(out).To(ContainSubstring("https://"),
				"the error says to use https: the address doesn't exist, so a failed fetch would stop the build too")
			Expect(out).NotTo(ContainSubstring(secret))
		})
	})

	Context("a missing variable", func() {
		It("stops alloy build, naming the source, the header and the variable", func() {
			root := newSite(rest("weather", api.URL+"/w.json", map[string]string{"Authorization": "Bearer ${ALLOY_TEST_KEY}"}, ""), "Home")
			out, err := build(root, nil)

			Expect(err).To(HaveOccurred(), "a missing key isn't a failed fetch: the build must stop")
			Expect(out).To(ContainSubstring("weather"))
			Expect(out).To(ContainSubstring("Authorization"))
			Expect(out).To(ContainSubstring("ALLOY_TEST_KEY"))
			Expect(api.headers("/w.json")).To(BeEmpty(), "nothing is sent without the key")
		})

		It("treats an empty variable as missing", func() {
			root := newSite(rest("weather", api.URL+"/w.json", map[string]string{"Authorization": "Bearer ${ALLOY_TEST_KEY}"}, ""), "Home")
			out, err := build(root, map[string]string{"ALLOY_TEST_KEY": ""})

			Expect(err).To(HaveOccurred())
			Expect(out).To(ContainSubstring("ALLOY_TEST_KEY"))
		})

		It("stops alloy serve", func() {
			root := newSite(rest("weather", api.URL+"/w.json", map[string]string{"Authorization": "Bearer ${ALLOY_TEST_KEY}"}, ""), "Home")
			out, session, _ := startServer(root, nil, "serve")

			Eventually(session, 30*time.Second).Should(gexec.Exit(1))
			Expect(string(out.Contents())).To(ContainSubstring("ALLOY_TEST_KEY"))
		})

		warnsInDev := func(args ...string) {
			GinkgoHelper()
			root := newSite(rest("weather", api.URL+"/w.json", map[string]string{"Authorization": "Bearer ${ALLOY_TEST_KEY}"}, ""),
				`<p id="w">[{{ site.data.weather.t }}]</p>`)
			out, _, base := startServer(root, nil, append([]string{"dev"}, args...)...)

			Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`),
				"alloy dev keeps going, so the rest of the site can be worked on")
			Expect(string(out.Contents())).To(MatchRegexp(`(?i)warning.*weather.*Authorization.*ALLOY_TEST_KEY`))
			Expect(get(base)).To(ContainSubstring(`<p id="w">[]</p>`))
			Expect(api.headers("/w.json")).To(BeEmpty())
		}

		It("warns in alloy dev and leaves that source empty", func() {
			warnsInDev()
		})

		It("warns in alloy dev --no-drafts too", func() {
			warnsInDev("--no-drafts")
		})
	})

	Context("keeping the value out of sight", func() {
		It("never shows the value in --verbose output or the fetch cache", func() {
			root := newSite(rest("weather", api.URL+"/w.json", map[string]string{"Authorization": "Bearer ${ALLOY_TEST_KEY}"}, "    cache: 3600\n"), "Home")
			out, err := build(root, key, "--verbose")
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(out).NotTo(ContainSubstring(secret))
			var cached []string
			filepath.WalkDir(filepath.Join(root, ".alloy", "fetch-cache"), func(path string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					b, _ := os.ReadFile(path)
					cached = append(cached, filepath.Base(path)+"\n"+string(b))
				}
				return nil
			})
			Expect(cached).NotTo(BeEmpty(), "the weather source is cached (issue #1560)")
			for _, c := range cached {
				Expect(c).NotTo(ContainSubstring(secret), "neither an entry's name nor its contents may hold the value")
			}
		})

		// A failed fetch stops the build (issue #1576).
		// The cache would keep the value on disk. A value that's too short to
		// look for in the output, or that comes back as a number, counts too.
		DescribeTable("doesn't cache a reply that repeats the value", func(path, value string) {
			root := newSite(rest("svc", api.URL+path, map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, "    cache: 3600\n"), "Home")
			out, err := build(root, map[string]string{"ALLOY_TEST_KEY": value})
			Expect(err).NotTo(HaveOccurred(), out)

			Expect(out).To(MatchRegexp(`warning.*svc.*ALLOY_TEST_KEY`))
			Expect(out).NotTo(ContainSubstring(value))
			Expect(filepath.Glob(filepath.Join(root, ".alloy", "fetch-cache", "*"))).To(BeEmpty())
		},
			Entry("as text", "/echo.json", secret),
			Entry("as a short text", "/echo.json", "k7#q"),
			Entry("as a number", "/echo-number.json", "482913650174"),
		)

		It("never shows the value when a fetch fails", func() {
			root := newSite(rest("broken", api.URL+"/broken.json", map[string]string{"Authorization": "Bearer ${ALLOY_TEST_KEY}"}, ""), "Home")
			out, err := build(root, key, "--verbose")

			Expect(err).To(HaveOccurred())
			Expect(api.headers("/broken.json")).To(HaveLen(1))
			Expect(api.headers("/broken.json")[0].Get("Authorization")).To(Equal("Bearer " + secret))
			Expect(out).To(MatchRegexp(`source "broken".*500`))
			Expect(out).NotTo(ContainSubstring(secret))
		})

		It("says the service refused the credentials on a 401", func() {
			root := newSite(rest("weather", api.URL+"/refused.json", map[string]string{"Authorization": "Bearer ${ALLOY_TEST_KEY}"}, ""), "Home")
			out, err := build(root, key)

			Expect(err).To(HaveOccurred())
			Expect(out).To(MatchRegexp(`source "weather".*401.*refused the credentials`))
			Expect(out).NotTo(ContainSubstring(secret))
		})

		It("hides the value in a GraphQL error message", func() {
			root := newSite(fmt.Sprintf("  gq:\n    type: graphql\n    endpoint: %q\n    query: \"{ q }\"\n    headers:\n      X-Api-Key: \"${ALLOY_TEST_KEY}\"\n",
				api.URL+"/graphql-error"), "Home")
			out, err := build(root, key)

			Expect(err).To(HaveOccurred())
			Expect(out).To(ContainSubstring("isn't a valid key"), "the service's message is shown")
			Expect(out).To(ContainSubstring("ALLOY_TEST_KEY"), "with the variable's name in place of its value")
			Expect(out).NotTo(ContainSubstring(secret))
		})

		It("gives plugins the variable's name in onConfig, not its value", func() {
			root := newSite(rest("weather", api.URL+"/w.json", map[string]string{"Authorization": "Bearer ${ALLOY_TEST_KEY}"}, ""),
				`<p id="plugin">{{ "" | seenAuth }}</p>`)
			write(root, "plugins/seen-auth.js", `let seen = "";
export default function(alloy) {
  alloy.hook('onConfig', {}, (config) => { seen = config.sources.weather.headers.Authorization; return config; });
  alloy.filter('seenAuth', () => seen);
}`)
			out, err := build(root, key)
			Expect(err).NotTo(HaveOccurred(), out)

			page, err := os.ReadFile(filepath.Join(root, "_site", "index.html"))
			Expect(err).NotTo(HaveOccurred())
			Expect(string(page)).To(ContainSubstring(`<p id="plugin">Bearer ${ALLOY_TEST_KEY}</p>`))
		})
	})

	Context("checking the output", func() {
		It("fails the build when a page holds the value, naming the file and the variable", func() {
			root := newSite(rest("svc", api.URL+"/echo.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""),
				`<p>{{ site.data.svc.echo }}</p>`)
			out, err := build(root, key)

			Expect(err).To(HaveOccurred(), "the service sent the key back, and the page printed it")
			Expect(out).To(ContainSubstring("index.html"))
			Expect(out).To(ContainSubstring("ALLOY_TEST_KEY"))
			Expect(out).NotTo(ContainSubstring(secret))
		})

		It("checks copied files too", func() {
			root := newSite(rest("weather", api.URL+"/w.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""), "Home")
			write(root, "static/keys.txt", "key="+secret+"\n")
			out, err := build(root, key)

			Expect(err).To(HaveOccurred())
			Expect(out).To(ContainSubstring("keys.txt"))
			Expect(out).NotTo(ContainSubstring(secret))
		})

		It("checks copied files on a site with no pages", func() {
			root := newSite(rest("weather", api.URL+"/w.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""), "Home")
			Expect(os.Remove(filepath.Join(root, "content", "index.md"))).To(Succeed())
			write(root, "static/keys.txt", "key="+secret+"\n")
			out, err := build(root, key)

			Expect(err).To(HaveOccurred())
			Expect(out).To(ContainSubstring("keys.txt"))
			Expect(out).NotTo(ContainSubstring(secret))
		})

		// Rewriting the file until the change shows also covers a write that
		// lands before the watcher has registered its folders.
		It("checks a file copied while alloy dev runs", func() {
			root := newSite(rest("weather", api.URL+"/w.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""), "Home")
			write(root, "static/keys.txt", "none\n")
			out, _, base := startServer(root, key, "dev")
			Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
			Expect(get(base)).NotTo(ContainSubstring("ALLOY_TEST_KEY"))

			Eventually(func() string {
				write(root, "static/keys.txt", "key="+secret+"\n")
				return get(base)
			}, 15*time.Second, 250*time.Millisecond).Should(
				And(ContainSubstring("ALLOY_TEST_KEY"), ContainSubstring("keys.txt")), "the page shows the build error")
			Expect(get(base)).NotTo(ContainSubstring(secret))
			Expect(string(out.Contents())).NotTo(ContainSubstring(secret))
		})

		// Copying a file doesn't fix a page, so it mustn't hide the page's error.
		It("keeps the last rebuild's error in alloy dev when a file is copied", func() {
			root := newSite(rest("weather", api.URL+"/w.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""), "Home")
			write(root, "static/keys.txt", "none\n")
			out, _, base := startServer(root, key, "dev")
			Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))

			// Rewrite the page as it is until the watcher reports it, then break
			// it once: a page and a file changed together count as one rebuild.
			page := func(body string) {
				write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\n"+body+"\n")
			}
			Eventually(func() bool {
				page("Home")
				return strings.Contains(string(out.Contents()), "rebuilding")
			}, 15*time.Second, 250*time.Millisecond).Should(BeTrue(), "the watcher must report a change first")
			page("{{ page.title | nosuchfilter }}")
			Eventually(func() string { return get(base) }, 15*time.Second, 100*time.Millisecond).Should(
				ContainSubstring("nosuchfilter"), "the page shows its error")
			copied := func(body string) {
				GinkgoHelper()
				write(root, "static/keys.txt", body)
				Eventually(func() string { return get(base + "keys.txt") }, 15*time.Second, 100*time.Millisecond).Should(Equal(body))
			}

			copied("key=" + secret + "\n")
			Eventually(func() string { return get(base) }, 15*time.Second, 100*time.Millisecond).Should(
				And(ContainSubstring("keys.txt"), ContainSubstring("nosuchfilter")), "both errors show")
			copied("none\n")
			Eventually(func() string { return get(base) }, 15*time.Second, 100*time.Millisecond).ShouldNot(ContainSubstring("keys.txt"))
			Expect(get(base)).To(ContainSubstring("nosuchfilter"), "the page still fails")
		})

		// A broken link prints as the page has it, so a key in one mustn't show
		// (issue #1757).
		It("hides the value in a broken link warning in alloy dev (issue #1757)", func() {
			const secret = "abc+123&secret/value" // written in other ways in HTML and in a URL
			root := newSite(rest("svc", api.URL+"/echo.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""), "Home")
			write(root, "static/logo.txt", "logo\n")
			out, _, base := startServer(root, map[string]string{"ALLOY_TEST_KEY": secret}, "dev")
			Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
			errorsFile := func() string {
				b, _ := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
				return string(b)
			}
			hidden := func(when string) {
				GinkgoHelper()
				for name, text := range map[string]string{"the terminal": string(out.Contents()), ".alloy/build-errors.json": errorsFile()} {
					Expect(text).To(ContainSubstring("/raw/${ALLOY_TEST_KEY}/"), "%s names the link %s", name, when)
					Expect(text).To(ContainSubstring("/escaped/${ALLOY_TEST_KEY}/"), "%s names the link %s", name, when)
					Expect(text).NotTo(MatchRegexp(`abc(\+|%2B)123`), "%s has the value %s", name, when)
				}
			}

			Eventually(func() string {
				write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\n"+
					"<a href=\"/raw/{{ site.data.svc.echo }}/\">1</a> <a href=\"/escaped/{{ site.data.svc.echo | url_encode }}/\">2</a> [3](/logo.txt)\n")
				return get(base)
			}, 15*time.Second, 250*time.Millisecond).Should(ContainSubstring("ALLOY_TEST_KEY"), "the page shows the build error")
			hidden("after a rebuild")

			// The links are checked again when a copied file goes.
			Expect(os.Remove(filepath.Join(root, "static/logo.txt"))).To(Succeed())
			Eventually(errorsFile, 15*time.Second, 100*time.Millisecond).Should(ContainSubstring("/logo.txt"))
			hidden("after a copied file changes")
		})

		// An error can have a value in it that came from a source's data, such
		// as a page's URL (issue #1777).
		DescribeTable("hides the value in an error (issue #1777)", func(shown string, files ...string) {
			root := newSite(rest("svc", api.URL+"/echo.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""), "Home")
			for i := 0; i+1 < len(files); i += 2 {
				write(root, files[i], files[i+1])
			}
			out, err := build(root, key)
			Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
			report, err := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
			Expect(err).NotTo(HaveOccurred())
			for name, text := range map[string]string{"the terminal": out, ".alloy/build-errors.json": string(report)} {
				Expect(text).To(ContainSubstring(shown), "%s names the variable", name)
				Expect(text).NotTo(ContainSubstring(secret), "%s has the value", name)
			}
		},
			Entry("two pages at one URL", "${ALLOY_TEST_KEY}/index.html",
				"content/a.md", "---\nlayout: default\nk: "+secret+"\npermalink: \"/{{ page.k }}/\"\n---\n",
				"content/b.md", "---\nlayout: default\nk: "+secret+"\npermalink: \"/{{ page.k }}/\"\n---\n"),
			Entry("a permalink that isn't a path", "https://${ALLOY_TEST_KEY}/",
				"content/a.md", "---\nlayout: default\nk: "+secret+"\npermalink: \"https://{{ page.k }}/\"\n---\n"),
			Entry("a plugin's own message", "bad reply: ${ALLOY_TEST_KEY}",
				"plugins/check.js", `export default function (alloy) {
  alloy.hook("onDataFetched", {}, (data) => { throw new Error("bad reply: " + data.svc.echo); });
}
`),
		)

		It("hides the value in a conflict and in the page manifest in alloy dev (issue #1777)", func() {
			root := newSite(rest("svc", api.URL+"/echo.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""), "Home")
			out, _, base := startServer(root, key, "dev")
			Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
			alloyFile := func(name string) string {
				b, _ := os.ReadFile(filepath.Join(root, ".alloy", name))
				return string(b)
			}
			page := "---\ntitle: %d\nlayout: default\nk: " + secret + "\npermalink: \"/{{ page.k }}/\"\n---\n"

			n := 0
			Eventually(func() string {
				n++
				write(root, "content/a.md", fmt.Sprintf(page, n))
				return alloyFile("page-manifest.json")
			}, 15*time.Second, 250*time.Millisecond).Should(ContainSubstring("content/a.md"))
			Expect(alloyFile("page-manifest.json")).To(ContainSubstring(`"/${ALLOY_TEST_KEY}/"`))

			write(root, "content/b.md", fmt.Sprintf(page, 0))
			Eventually(func() string { return get(base) }, 15*time.Second, 100*time.Millisecond).Should(ContainSubstring("content/b.md"), "the page shows the conflict")
			for name, text := range map[string]string{
				"the terminal": string(out.Contents()), "the page": get(base),
				"build-errors.json": alloyFile("build-errors.json"), "page-manifest.json": alloyFile("page-manifest.json"),
			} {
				Expect(text).NotTo(ContainSubstring(secret), "%s has the value", name)
			}
		})

		// Guards for the fix of #1757: a link's target can have a part of the
		// value, or the value in another form.
		DescribeTable("hides the value in a broken link's target in alloy dev (issue #1757)", func(value, part, body string) {
			root := newSite(rest("svc", api.URL+"/ok.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""), "Home")
			out, _, _ := startServer(root, map[string]string{"ALLOY_TEST_KEY": value}, "dev")
			Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
			errorsFile := func() string {
				b, _ := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
				return string(b)
			}
			Eventually(func() string {
				write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\n"+body+"\n")
				return errorsFile()
			}, 15*time.Second, 250*time.Millisecond).Should(ContainSubstring("missing"))
			Expect(errorsFile()).NotTo(ContainSubstring(part))
			Expect(string(out.Contents())).To(ContainSubstring("missing"))
			Expect(string(out.Contents())).NotTo(ContainSubstring(part))
		},
			Entry("when .. takes away a part of it", "abcdefgh/ijklmnop", "abcdefgh", `<a href="/abcdefgh/ijklmnop/../missing">1</a>`),
			Entry("when it's in the page's <base>", "abcdefgh%32ijklmnop", "ijklmnop", `<base href="/abcdefgh%32ijklmnop/"><a href="missing">1</a>`),
		)

		It("stops alloy serve when a copied file gets the value", func() {
			root := newSite(rest("weather", api.URL+"/w.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""), "Home")
			write(root, "static/keys.txt", "none\n")
			out, session, _ := startServer(root, key, "serve")
			Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))

			Eventually(func() int {
				write(root, "static/keys.txt", "key="+secret+"\n")
				return session.ExitCode()
			}, 15*time.Second, 250*time.Millisecond).Should(Equal(1))
			Expect(string(out.Contents())).To(And(ContainSubstring("ALLOY_TEST_KEY"), ContainSubstring("keys.txt")))
			Expect(string(out.Contents())).NotTo(ContainSubstring(secret))
		})

		It("doesn't look for values shorter than 8 characters", func() {
			root := newSite(rest("svc", api.URL+"/echo.json", map[string]string{"X-Api-Key": "${ALLOY_TEST_KEY}"}, ""),
				`<p>{{ site.data.svc.echo }}</p>`)
			out, err := build(root, map[string]string{"ALLOY_TEST_KEY": "1"})

			Expect(err).NotTo(HaveOccurred(), "a value such as 1 would match everywhere:\n%s", out)
		})
	})

	It("keeps two sources with the same URL and different headers apart in the cache (issue #1560)", func() {
		root := newSite(
			rest("a", api.URL+"/w.json", map[string]string{"X-Account": "a"}, "    cache: 3600\n")+
				rest("b", api.URL+"/w.json", map[string]string{"X-Account": "b"}, "    cache: 3600\n"),
			"Home")
		out, err := build(root, nil)
		Expect(err).NotTo(HaveOccurred(), out)
		out, err = build(root, nil)
		Expect(err).NotTo(HaveOccurred(), out)

		got := api.headers("/w.json")
		Expect(got).To(HaveLen(2), "each source is fetched once, and served from its own entry after")
		accounts := []string{got[0].Get("X-Account"), got[1].Get("X-Account")}
		Expect(accounts).To(ConsistOf("a", "b"))
	})

	// Guard: without headers, nothing changes.
	It("sends no extra headers from a source without headers", func() {
		root := newSite(rest("weather", api.URL+"/w.json", nil, ""), "Home")
		out, err := build(root, nil)
		Expect(err).NotTo(HaveOccurred(), out)

		Expect(api.headers("/w.json")).To(HaveLen(1))
		Expect(api.headers("/w.json")[0].Get("Authorization")).To(BeEmpty())
	})
})
