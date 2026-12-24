package integration_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── cache works for rest and graphql sources (issue #1560) ──────────────
// A rest or graphql source with `cache: N` is fetched once, then served
// from .alloy/fetch-cache/ until the entry is N seconds old. Before, every
// build fetched them again: the rest entry's file name was the URL, so the
// save failed and the error was dropped; the configured time wasn't used;
// and graphql had no caching at all.
//
// An entry is named by a hash of the source's type, URL or endpoint, query
// and headers as written, so two sources never share one by mistake and
// changing the address starts a new entry. A source without `cache` is
// fetched on every build. --refetch, now on alloy build too, skips the
// cache and saves the fresh result. An entry that can't be saved is a
// warning that names the source.
//
// The specs run the real binary against a local stand-in server that counts
// its requests.
//
// See PLAN.md → "Caching rest and graphql sources (issue #1560)".

// sourceServer answers GET /w.json with {"t": <value>} and POST /graphql
// with {"data": {"q": <the query>}}, and counts each.
type sourceServer struct {
	*httptest.Server
	mu    sync.Mutex
	value string
	gets  map[string]int // by path and query string
	posts map[string]int // by GraphQL query
}

func newSourceServer() *sourceServer {
	s := &sourceServer{value: "first", gets: map[string]int{}, posts: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			s.gets[r.URL.RequestURI()]++
			json.NewEncoder(w).Encode(map[string]string{"t": s.value})
		case http.MethodPost:
			var body struct{ Query string }
			b, _ := io.ReadAll(r.Body)
			json.Unmarshal(b, &body)
			s.posts[body.Query]++
			json.NewEncoder(w).Encode(map[string]interface{}{"data": map[string]string{"q": body.Query + ":" + s.value}})
		}
	}))
	return s
}

func (s *sourceServer) setValue(v string) { s.mu.Lock(); s.value = v; s.mu.Unlock() }
func (s *sourceServer) getCount(uri string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gets[uri]
}
func (s *sourceServer) postCount(q string) int { s.mu.Lock(); defer s.mu.Unlock(); return s.posts[q] }

var _ = Describe("cache works for rest and graphql sources (issue #1560)", func() {
	var (
		binary string
		srv    *sourceServer
	)

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
		srv = newSourceServer()
		DeferCleanup(srv.Close)
	})

	write := func(root, rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	// newSite makes a site with the given sources block, and a home page
	// that prints each source's data.
	newSite := func(sources, body string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\nsources:\n"+sources)
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\n"+body+"\n")
		return root
	}

	build := func(root string, args ...string) string {
		GinkgoHelper()
		cmd := exec.Command(binary, append([]string{"build"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
		return string(out)
	}

	home := func(root string) string {
		GinkgoHelper()
		b, err := os.ReadFile(filepath.Join(root, "_site", "index.html"))
		Expect(err).NotTo(HaveOccurred())
		return string(b)
	}

	entries := func(root string) []string {
		GinkgoHelper()
		var names []string
		dir := filepath.Join(root, ".alloy", "fetch-cache")
		filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				rel, _ := filepath.Rel(dir, path)
				names = append(names, rel)
			}
			return nil
		})
		return names
	}

	rest := func(name, uri string, cache int) string {
		s := fmt.Sprintf("  %s:\n    type: rest\n    url: %q\n", name, srv.URL+uri)
		if cache > 0 {
			s += fmt.Sprintf("    cache: %d\n", cache)
		}
		return s
	}
	graphql := func(name, query string, cache int) string {
		s := fmt.Sprintf("  %s:\n    type: graphql\n    endpoint: %q\n    query: %q\n", name, srv.URL+"/graphql", query)
		if cache > 0 {
			s += fmt.Sprintf("    cache: %d\n", cache)
		}
		return s
	}

	It("fetches a rest source once, then serves it from the cache", func() {
		root := newSite(rest("weather", "/w.json", 3600), `<p id="w">{{ site.data.weather.t }}</p>`)
		build(root)
		srv.setValue("second")
		build(root)

		Expect(srv.getCount("/w.json")).To(Equal(1), "the second build must use the cache")
		Expect(home(root)).To(ContainSubstring(`<p id="w">first</p>`), "the cached data reaches the page")
		Expect(entries(root)).To(HaveLen(1), "one entry in .alloy/fetch-cache/")
	})

	It("fetches a graphql source once, then serves it from the cache", func() {
		root := newSite(graphql("gq", "{ t }", 3600), `<p id="q">{{ site.data.gq.q }}</p>`)
		build(root)
		srv.setValue("second")
		build(root)

		Expect(srv.postCount("{ t }")).To(Equal(1))
		Expect(home(root)).To(ContainSubstring(`<p id="q">{ t }:first</p>`))
		Expect(entries(root)).To(HaveLen(1))
	})

	It("keeps two graphql sources with the same endpoint apart", func() {
		root := newSite(graphql("a", "{ a }", 3600)+graphql("b", "{ b }", 3600),
			`<p id="a">{{ site.data.a.q }}</p><p id="b">{{ site.data.b.q }}</p>`)
		build(root)
		build(root)

		html := home(root)
		Expect(html).To(ContainSubstring(`<p id="a">{ a }:first</p>`))
		Expect(html).To(ContainSubstring(`<p id="b">{ b }:first</p>`))
		Expect(srv.postCount("{ a }")).To(Equal(1))
		Expect(srv.postCount("{ b }")).To(Equal(1))
		Expect(entries(root)).To(HaveLen(2))
	})

	It("names an entry with a file name that works on every platform", func() {
		root := newSite(rest("weather", "/w.json?city=a:b&x=1", 3600), `<p id="w">{{ site.data.weather.t }}</p>`)
		build(root)
		build(root)

		Expect(srv.getCount("/w.json?city=a:b&x=1")).To(Equal(1))
		names := entries(root)
		Expect(names).To(HaveLen(1))
		Expect(names[0]).To(MatchRegexp(`^[A-Za-z0-9._-]+$`),
			"no folders, and no : or ? (Windows doesn't allow them in file names)")
	})

	It("fetches again once the entry is older than cache", func() {
		root := newSite(rest("weather", "/w.json", 1), `<p id="w">{{ site.data.weather.t }}</p>`)
		build(root)
		time.Sleep(2100 * time.Millisecond)
		srv.setValue("second")
		build(root)

		Expect(srv.getCount("/w.json")).To(Equal(2), "cache: 1 keeps an entry for one second")
		Expect(home(root)).To(ContainSubstring(`<p id="w">second</p>`))
	})

	It("fetches the new address when the URL changes", func() {
		root := newSite(rest("weather", "/w.json", 3600), `<p id="w">{{ site.data.weather.t }}</p>`)
		build(root)
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\nsources:\n"+rest("weather", "/w2.json", 3600))
		build(root)

		Expect(srv.getCount("/w2.json")).To(Equal(1),
			"an entry belongs to its address: the old address's data mustn't be served")
	})

	It("skips the cache with alloy build --refetch, and saves the fresh result", func() {
		root := newSite(rest("weather", "/w.json", 3600), `<p id="w">{{ site.data.weather.t }}</p>`)
		build(root)
		srv.setValue("second")
		build(root, "--refetch")

		Expect(srv.getCount("/w.json")).To(Equal(2))
		Expect(home(root)).To(ContainSubstring(`<p id="w">second</p>`))

		srv.setValue("third")
		build(root)
		Expect(srv.getCount("/w.json")).To(Equal(2), "the fresh result was saved, so the next build uses it")
		Expect(home(root)).To(ContainSubstring(`<p id="w">second</p>`))
	})

	It("warns, naming the source, when an entry can't be saved", func() {
		root := newSite(rest("weather", "/w.json", 3600), `<p id="w">{{ site.data.weather.t }}</p>`)
		write(root, ".alloy/fetch-cache", "a file where the cache folder goes")
		out := build(root)

		Expect(out).To(MatchRegexp(`(?i)warning.*weather`), "the build goes on, with a warning that names the source")
		Expect(home(root)).To(ContainSubstring(`<p id="w">first</p>`))
	})

	// Guard: a source without cache is fetched on every build.
	It("fetches a source without cache on every build", func() {
		root := newSite(rest("weather", "/w.json", 0)+graphql("gq", "{ t }", 0),
			`<p id="w">{{ site.data.weather.t }}</p>`)
		build(root)
		build(root)

		Expect(srv.getCount("/w.json")).To(Equal(2))
		Expect(srv.postCount("{ t }")).To(Equal(2))
		Expect(entries(root)).To(BeEmpty())
	})
})
