package pipeline_test

import (
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/cache"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/pipeline"
	"github.com/zeroedin/alloy/internal/plugin"
)

// ── alloy dev re-renders everything after a content hook fails (issue #1457) ──
// In alloy dev, a rebuild where onContentLoaded or onDataCascadeReady fails
// writes its pages without that hook's fields: the hook's changes are
// dropped, with a warning. Later rebuilds re-render only what changed, so
// the rest kept the output without the fields until something made a
// rebuild re-render everything.
//
// The rule: after a rebuild in which a content hook's changes were dropped,
// the next rebuild re-renders every page and regenerates the taxonomy pages,
// as a front matter edit does (issue #1320). That stays pending until a
// rebuild applies every content hook's changes. A hook's changes are
// dropped when it returns an error, runs past its time limit, returns the
// wrong number of pages, or returns an entry that matches no page. That
// holds for an incremental rebuild, and for a full rebuild in alloy dev,
// where a timeout is only a warning. A one-shot alloy build is unaffected.
//
// The specs use a Node plugin that reads how to behave from mode.txt in the
// project root, so they can make it fail on demand without a content edit,
// which would re-render everything by itself. The full-rebuild case is in
// test/integration/dev_hook_failure_test.go: only the alloy dev command
// runs a full rebuild between incremental ones.
//
// See PLAN.md → "After a content hook fails, the next rebuild re-renders
// everything (issue #1457)".
var _ = Describe("alloy dev re-renders everything after a content hook fails (issue #1457)", func() {
	const (
		modeOK      = "ok"
		modeError   = "error"
		modeTimeout = "timeout"
		modeCount   = "count"
		modeMatch   = "match"
	)

	// hookJS sets every page's excerpt to "E", or fails as mode.txt says:
	// throws, sleeps 800ms, past the 300ms limit, drops a page, or renames the
	// first page's path.
	const hookJS = `import fs from 'node:fs';
export const runtime = "node";
export default function(alloy) {
  alloy.hook('onContentLoaded', { pages: true }, async (pages) => {
    let mode = 'ok';
    try { mode = fs.readFileSync('mode.txt', 'utf8').trim(); } catch (e) {}
    if (mode === 'error') throw new Error('hook failed');
    if (mode === 'timeout') await new Promise(r => setTimeout(r, 800));
    let out = pages.map(p => ({ ...p, frontMatter: { ...p.frontMatter, excerpt: 'E' } }));
    if (mode === 'count') out = out.slice(1);
    if (mode === 'match') out[0] = { ...out[0], path: 'no/such/page.md' };
    return out;
  });
}
`

	write := func(root, rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0o755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0o644)).To(Succeed())
	}
	read := func(root, rel string) string {
		GinkgoHelper()
		out, err := os.ReadFile(filepath.Join(root, "_site", rel))
		Expect(err).NotTo(HaveOccurred(), "%s must exist in the output", rel)
		return string(out)
	}
	post := func(title, body string) string {
		return "---\ntitle: " + title + "\ndate: 2026-01-01\ntags: [\"a\"]\nlayout: post\n---\n" + body
	}

	type site struct {
		root  string
		cfg   *config.Config
		state *pipeline.PipelineState
		cache *cache.Cache
	}
	setMode := func(s *site, mode string) {
		GinkgoHelper()
		write(s.root, "mode.txt", mode)
	}

	// newSite writes a site whose home page and tag page list each post's
	// excerpt. An onContentLoaded hook sets every page's excerpt to "E",
	// or fails as mode.txt says.
	newSite := func() *site {
		GinkgoHelper()
		if plugin.CheckNodeAvailable() != nil {
			Skip("node is not installed")
		}
		root := GinkgoT().TempDir()
		list := "{% if p.layout == 'post' %}[{{ p.title }}={{ p.excerpt }}]{% endif %}"
		write(root, "layouts/default.liquid", "{{ content }}")
		write(root, "layouts/post.liquid", "{{ content }}")
		write(root, "layouts/solo.liquid", "SOLO1:{{ content }}")
		write(root, "layouts/home.liquid", "LIST:{% for p in site.pages %}"+list+"{% endfor %}")
		write(root, "layouts/taxonomies/tags.liquid", "TAG:{% for p in taxonomy.pages %}"+list+"{% endfor %}")
		write(root, "content/index.md", "---\ntitle: Home\nlayout: home\n---\nhome")
		write(root, "content/solo.md", "---\ntitle: Solo\nlayout: solo\n---\nsolo")
		write(root, "content/blog/one.md", post("One", "first"))
		write(root, "content/blog/two.md", post("Two", "second"))
		cfg := &config.Config{
			Title:       "Hook Failure",
			BaseURL:     "https://example.com",
			ProjectRoot: root,
			Build:       config.BuildConfig{Output: filepath.Join(root, "_site")},
			Structure:   config.StructureConfig{Content: "content", Layouts: "layouts"},
			Taxonomies:  map[string]*config.TaxonomyConfig{"tags": {}},
		}
		write(root, "plugins/excerpt.js", hookJS)
		write(root, "mode.txt", modeOK)
		cfg.Plugins.Timeout = 300
		config.ApplyDefaults(cfg)
		registry, hooks, _ := pipeline.DiscoverPlugins(cfg)
		DeferCleanup(registry.Close)
		s := &site{root: root, cfg: cfg}

		state, err := pipeline.InitPipelineState(cfg, registry, hooks)
		Expect(err).NotTo(HaveOccurred())
		s.state = state
		first, err := pipeline.Build(cfg, pipeline.BuildOptions{PipelineState: state, CaptureRenderedContent: true})
		Expect(err).NotTo(HaveOccurred())
		s.cache = first.Cache
		Expect(read(root, "index.html")).To(ContainSubstring("[One=E]"), "sanity: the hook ran on the first build")
		return s
	}

	rebuild := func(s *site, rel, body string) *pipeline.BuildResult {
		GinkgoHelper()
		write(s.root, rel, body)
		result, err := pipeline.BuildIncremental(s.cfg, nil, s.cache, []string{rel},
			pipeline.BuildOptions{PipelineState: s.state, CaptureRenderedContent: true})
		Expect(err).NotTo(HaveOccurred())
		s.cache = result.Cache
		return result
	}
	// editSolo edits a layout only solo.md uses: on its own, that
	// re-renders only solo.md.
	n := 0
	editSolo := func(s *site) *pipeline.BuildResult {
		GinkgoHelper()
		n++
		return rebuild(s, "layouts/solo.liquid", "SOLO"+string(rune('A'+n))+":{{ content }}")
	}
	// failRebuild edits post One's body with the hook failing as mode says.
	// With a content hook, a body edit re-renders every page (issue #1437),
	// so every page comes out without the excerpt.
	failRebuild := func(s *site, mode string) {
		GinkgoHelper()
		setMode(s, mode)
		rebuild(s, "content/blog/one.md", post("One", "edited"))
		Expect(read(s.root, "index.html")).To(ContainSubstring("[One=]"), "sanity: the failed hook's excerpt is gone")
		setMode(s, modeOK)
		if mode == modeTimeout {
			// The plugin's Node process is still sleeping; let it finish,
			// or the next call times out too.
			time.Sleep(time.Second)
		}
	}
	expectAllBack := func(s *site, result *pipeline.BuildResult) {
		GinkgoHelper()
		Expect(result.PagesRendered).To(ContainElements("index.md", "blog/two.md"),
			"after a failed content hook, the next rebuild must re-render every page")
		Expect(read(s.root, "index.html")).To(ContainSubstring("[One=E]"))
		Expect(read(s.root, "index.html")).To(ContainSubstring("[Two=E]"))
		Expect(read(s.root, "tags/a/index.html")).To(ContainSubstring("[One=E]"))
	}

	for _, c := range []struct {
		name string
		mode string
	}{
		{"returns an error", modeError},
		{"runs past its time limit", modeTimeout},
		{"returns the wrong number of pages", modeCount},
		{"returns an entry that matches no page", modeMatch},
	} {
		c := c
		It("re-renders everything on the next rebuild after a hook "+c.name, func() {
			s := newSite()
			failRebuild(s, c.mode)
			expectAllBack(s, editSolo(s))
		})
	}

	It("keeps the full re-render pending until a rebuild's hooks succeed", func() {
		s := newSite()
		failRebuild(s, modeError)
		// The hook fails again on the next rebuild: still pending.
		setMode(s, modeError)
		editSolo(s)
		setMode(s, modeOK)
		expectAllBack(s, editSolo(s))
	})

	It("stays incremental once a rebuild's hooks succeed again (guard)", func() {
		s := newSite()
		failRebuild(s, modeError)
		editSolo(s) // re-renders everything; the hook succeeds
		result := editSolo(s)
		Expect(result.PagesRendered).To(ContainElement("solo.md"))
		Expect(result.PagesRendered).NotTo(ContainElement("blog/two.md"))
	})

	It("stays incremental when the hooks never failed (guard)", func() {
		s := newSite()
		result := editSolo(s)
		Expect(result.PagesRendered).To(ContainElement("solo.md"))
		Expect(result.PagesRendered).NotTo(ContainElement("blog/two.md"))
	})
})
