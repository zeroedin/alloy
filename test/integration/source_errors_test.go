package integration_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── A source that fails to fetch fails the build (issue #1576) ─────────
// A rest or graphql source whose data the build doesn't get now fails the
// build, as a plugin source already did. Before, the build printed
// "warning: fetching source <name>: …" and went on without the data, and
// a GraphQL response with an errors array was used as if it were good.
// The error names the source; for GraphQL it includes the server's
// message. Nothing is cached, so the next build fetches again.
//
// See PLAN.md → "A source that fails to fetch fails the build (issue #1576)".

// failingSourceServer answers GET /w.json and POST /graphql with the body
// and status it's set to, and counts the POSTs.
type failingSourceServer struct {
	*httptest.Server
	mu     sync.Mutex
	status int
	body   string
	posts  int
}

func newFailingSourceServer() *failingSourceServer {
	s := &failingSourceServer{status: http.StatusOK, body: `{}`}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.Method == http.MethodPost {
			s.posts++
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(s.status)
		fmt.Fprint(w, s.body)
	}))
	return s
}

func (s *failingSourceServer) answer(status int, body string) {
	s.mu.Lock()
	s.status, s.body = status, body
	s.mu.Unlock()
}

func (s *failingSourceServer) postCount() int { s.mu.Lock(); defer s.mu.Unlock(); return s.posts }

var _ = Describe("a source that fails to fetch fails the build (issue #1576)", func() {
	var (
		binary string
		srv    *failingSourceServer
	)

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
		srv = newFailingSourceServer()
		DeferCleanup(srv.Close)
	})

	write := func(root, rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	newSite := func(source, body string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\nsources:\n"+source)
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\n"+body+"\n")
		return root
	}

	build := func(root string) (string, error) {
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	rest := func() string {
		return fmt.Sprintf("  weather:\n    type: rest\n    url: %q\n", srv.URL+"/w.json")
	}
	graphql := func(cache string) string {
		return fmt.Sprintf("  gq:\n    type: graphql\n    endpoint: %q\n    query: \"{ q }\"\n", srv.URL+"/graphql") + cache
	}

	It("fails the build when a rest source answers with an error status", func() {
		srv.answer(http.StatusInternalServerError, `{"error": "down"}`)
		root := newSite(rest(), `<p>{{ site.data.weather.t }}</p>`)

		out, err := build(root)
		Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
		Expect(out).To(ContainSubstring(`source "weather"`))
		Expect(out).To(ContainSubstring("500"))
	})

	It("fails the build when a graphql response has errors and no data", func() {
		srv.answer(http.StatusOK, `{"data": null, "errors": [{"message": "upstream timed out"}]}`)
		root := newSite(graphql(""), `<p>{{ site.data.gq.q }}</p>`)

		out, err := build(root)
		Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
		Expect(out).To(ContainSubstring(`source "gq"`))
		Expect(out).To(ContainSubstring("upstream timed out"))
	})

	It("fails the build when a graphql response has errors and part of the data", func() {
		srv.answer(http.StatusOK, `{"data": {"q": "part"}, "errors": [{"message": "field r failed"}]}`)
		root := newSite(graphql(""), `<p>{{ site.data.gq.q }}</p>`)

		out, err := build(root)
		Expect(err).To(HaveOccurred(), "partial data isn't the data the build needs:\n%s", out)
		Expect(out).To(ContainSubstring(`source "gq"`))
		Expect(out).To(ContainSubstring("field r failed"))
	})

	// A server can refuse a query with an HTTP error and say why in an
	// errors array, as for a query it can't parse.
	It("includes the server's messages when a graphql source answers with an error status", func() {
		srv.answer(http.StatusBadRequest, `{"errors": [{"message": "Cannot query field q"}]}`)
		root := newSite(graphql(""), `<p>{{ site.data.gq.q }}</p>`)

		out, err := build(root)
		Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
		Expect(out).To(ContainSubstring(`source "gq"`))
		Expect(out).To(ContainSubstring("400"))
		Expect(out).To(ContainSubstring("Cannot query field q"))
	})

	// A type Alloy doesn't know, such as a typo, is never fetched, so the
	// build doesn't get its data either.
	It("fails the build when a source's type is unknown", func() {
		root := newSite(fmt.Sprintf("  weather:\n    type: rset\n    url: %q\n", srv.URL+"/w.json"), `<p>{{ site.data.weather.t }}</p>`)

		out, err := build(root)
		Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
		Expect(out).To(ContainSubstring(`source "weather"`))
		Expect(out).To(ContainSubstring(`"rset"`), "the error names the type to fix")
	})

	It("caches nothing for a failed source, so the next build fetches it again", func() {
		srv.answer(http.StatusOK, `{"data": null, "errors": [{"message": "upstream timed out"}]}`)
		root := newSite(graphql("    cache: 3600\n"), `<p id="q">{{ site.data.gq.q }}</p>`)
		out, err := build(root)
		Expect(err).To(HaveOccurred(), "the first build must fail:\n%s", out)

		srv.answer(http.StatusOK, `{"data": {"q": "good"}}`)
		out, err = build(root)
		Expect(err).NotTo(HaveOccurred(), out)
		Expect(srv.postCount()).To(Equal(2), "the failed response must not be cached")
		b, err := os.ReadFile(filepath.Join(root, "_site", "index.html"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(b)).To(ContainSubstring(`<p id="q">good</p>`))
	})
})
