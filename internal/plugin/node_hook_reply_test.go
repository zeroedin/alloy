//go:build !windows

package plugin_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/content"
	"github.com/zeroedin/alloy/internal/ordered"
	"github.com/zeroedin/alloy/internal/plugin"
)

// ── A Node per-page hook's reply leaves front matter out (issue #1508) ────
// onPageRendered, onContentTransformed and onFormatRendered give a hook the
// page's front matter as read-only context. Alloy never reads it from the
// hook's return: it applies html, content, toc and addDependencies, and it
// hands the next hook in a chain the page's own front matter (issue #1216).
//
// The Node bridge sent it back all the same, and Alloy decoded it for every
// page. A page's front matter holds all of the site's global data, so on a
// site with 145 KB of global data and 838 pages, a build with one
// onPageRendered hook took about 10s, nearly all of it reading replies.
//
// The rule: on these three hooks, the reply from Node carries every key of
// the hook's return except frontMatter. The hook still gets the front
// matter, and everything else it returns still comes back.
//
// See PLAN.md → "A Node per-page hook's reply leaves front matter out
// (issue #1508)".
var _ = Describe("A Node per-page hook's reply leaves front matter out (issue #1508)", func() {
	// Each hook adds the number of front matter keys it got to the page's
	// body, adds keys of its own, and returns the page object.
	const hooksJS = `export const runtime = "node";
const mark = (page, field) => {
  page[field] = page[field] + "|keys=" + Object.keys(page.frontMatter).length;
  page.addDependencies = ["elements/tag.txt"];
  page.extra = { zeta: 1, alpha: 2 };
  return page;
};
export default function (alloy) {
  alloy.hook("onPageRendered", {}, (page) => mark(page, "html"));
  alloy.hook("onContentTransformed", {}, (page) => mark(page, "html"));
  alloy.hook("onFormatRendered", {}, (page) => mark(page, "content"));
  alloy.hook("onDataFetched", {}, (data) => ({ frontMatter: { kept: true }, nav: data.nav }));
  alloy.hook("onContentLoaded", {}, (pages) =>
    pages.map((p) => ({ ...p, frontMatter: { ...p.frontMatter, added: "yes" } })));
}
`

	newRuntime := func(js string) *plugin.NodeRuntime {
		GinkgoHelper()
		if plugin.CheckNodeAvailable() != nil {
			Skip("node is not installed")
		}
		dir := GinkgoT().TempDir()
		plugin.ResetStalePIDCleanup(dir)
		path := filepath.Join(dir, "hooks.js")
		Expect(os.WriteFile(path, []byte(js), 0o644)).To(Succeed())
		rt := plugin.NewNodeRuntime()
		rt.SetProjectRoot(dir)
		DeferCleanup(rt.Close)
		Expect(rt.EvalFile(path)).To(Succeed())
		return rt
	}

	// frontMatter returns front matter with n keys, each about 120 bytes.
	frontMatter := func(n int) map[string]interface{} {
		fm := make(map[string]interface{}, n)
		for i := 0; i < n; i++ {
			fm[fmt.Sprintf("key%05d", i)] = strings.Repeat("v", 100)
		}
		return fm
	}

	// The three per-page hooks: the payload Alloy sends each, and the field
	// that holds the page's body.
	perPage := []struct {
		name, body string
		payload    func(fm map[string]interface{}) interface{}
	}{
		{"onPageRendered", "html", func(fm map[string]interface{}) interface{} {
			return plugin.HookRenderedPayload{HTML: "<p>x</p>", FrontMatter: fm, URL: "/a/", Path: "a.md"}
		}},
		{"onContentTransformed", "html", func(fm map[string]interface{}) interface{} {
			return plugin.HookTransformPayload{HTML: "<p>x</p>", FrontMatter: fm, URL: "/a/", Path: "a.md",
				TOC: []content.TOCEntry{{ID: "intro", Text: "Intro", Level: 2}}}
		}},
		{"onFormatRendered", "content", func(fm map[string]interface{}) interface{} {
			return plugin.HookFormatRenderedPayload{Format: "json", Content: "<p>x</p>", FrontMatter: fm, URL: "/a/", Path: "a.md"}
		}},
	}

	object := func(v interface{}) *ordered.Map {
		GinkgoHelper()
		m, ok := v.(*ordered.Map)
		Expect(ok).To(BeTrue(), "a hook's object result must be an *ordered.Map, got %T", v)
		return m
	}

	// call runs a hook and returns its object result.
	call := func(rt *plugin.NodeRuntime, name string, payload interface{}) *ordered.Map {
		GinkgoHelper()
		result, err := rt.CallHook(name, payload)
		Expect(err).NotTo(HaveOccurred())
		return object(result)
	}

	for _, h := range perPage {
		h := h
		It("leaves frontMatter out of what "+h.name+" gives back", func() {
			rt := newRuntime(hooksJS)
			m := call(rt, h.name, h.payload(frontMatter(3)))
			Expect(m.Get(h.body)).To(Equal("<p>x</p>|keys=3"), "sanity: the hook got the page's front matter")
			Expect(m.Has("frontMatter")).To(BeFalse(),
				"front matter is read-only context: the reply must not carry it back, got keys %v", m.Keys())
		})

		// 2,000 keys make about 250 KB of front matter. The reply to a page
		// with them must be no bigger than the reply to a page with one key,
		// give or take the digits of the key count in the body.
		It("keeps "+h.name+"'s reply the same size however large the front matter is", func() {
			rt := newRuntime(hooksJS)
			read := plugin.CountReplyBytes(rt)

			call(rt, h.name, h.payload(frontMatter(1)))
			small := read()

			result := call(rt, h.name, h.payload(frontMatter(2000)))
			large := read() - small
			Expect(result.Get(h.body)).To(Equal("<p>x</p>|keys=2000"),
				"sanity: the hook got all of the page's front matter")
			Expect(large-small).To(BeNumerically("<", 1024),
				"the reply must not grow with the front matter: %d bytes for 1 key, %d bytes for 2,000 keys", small, large)
		})

		It("still gives back everything else "+h.name+" returns (guard)", func() {
			rt := newRuntime(hooksJS)
			m := call(rt, h.name, h.payload(frontMatter(3)))
			Expect(m.Get(h.body)).To(Equal("<p>x</p>|keys=3"))
			Expect(m.Get("url")).To(Equal("/a/"))
			Expect(m.Get("path")).To(Equal("a.md"))
			Expect(m.Get("addDependencies")).To(Equal([]interface{}{"elements/tag.txt"}))
			Expect(object(m.Get("extra")).Keys()).To(Equal([]string{"zeta", "alpha"}),
				"a key the hook adds comes back, with its keys in order")
			if h.name == "onContentTransformed" {
				toc, ok := m.Get("toc").([]interface{})
				Expect(ok).To(BeTrue(), "toc comes back as a list, got %T", m.Get("toc"))
				Expect(toc).To(HaveLen(1))
				Expect(object(toc[0]).Get("id")).To(Equal("intro"))
			}
		})
	}

	// A build runs onPageRendered for every page on the worker pool.
	It("leaves frontMatter out for every page of a batch", func() {
		rt := newRuntime(hooksJS)
		payloads := make([]interface{}, 5)
		for i := range payloads {
			payloads[i] = plugin.HookRenderedPayload{
				HTML: fmt.Sprintf("<p>%d</p>", i), FrontMatter: frontMatter(i + 1), URL: "/a/", Path: "a.md",
			}
		}
		results, err := rt.BatchCallHook("onPageRendered", payloads, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(results).To(HaveLen(len(payloads)))
		for i, result := range results {
			m := object(result)
			Expect(m.Get("html")).To(Equal(fmt.Sprintf("<p>%d</p>|keys=%d", i, i+1)))
			Expect(m.Has("frontMatter")).To(BeFalse(), "page %d: got keys %v", i, m.Keys())
		}
	})

	// The next hook in a chain gets the page's own front matter, which Alloy
	// puts back after every hook (issue #1216). Here a Node hook runs first
	// and a hook without Node second (by priority), each from its own plugin
	// file.
	It("still gives the next hook in a chain the page's front matter (guard)", func() {
		if plugin.CheckNodeAvailable() != nil {
			Skip("node is not installed")
		}
		dir := GinkgoT().TempDir()
		plugin.ResetStalePIDCleanup(dir)
		Expect(os.WriteFile(filepath.Join(dir, "a-node.js"), []byte(`export const runtime = "node";
export default function (alloy) {
  alloy.hook("onPageRendered", { priority: 10 }, (page) => { page.html += "|node=" + page.frontMatter.title; return page; });
}
`), 0o644)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(dir, "b-next.js"), []byte(`export default function (alloy) {
  alloy.hook("onPageRendered", { priority: 90 }, (page) => { page.html += "|next=" + page.frontMatter.title; return page; });
}
`), 0o644)).To(Succeed())
		reg := plugin.NewRegistry(dir)
		DeferCleanup(reg.Close)
		hooks := plugin.NewHookRegistry()
		Expect(reg.DiscoverPlugins()).To(Succeed())
		Expect(reg.LoadPlugins(hooks)).To(BeEmpty(), "sanity: the plugins load")
		Expect(reg.LoadErrors()).To(BeEmpty(), "sanity: the plugins load")

		results, err := hooks.RunBatchWithTimeout(plugin.OnPageRendered, []interface{}{
			plugin.HookRenderedPayload{HTML: "<p>x</p>", FrontMatter: map[string]interface{}{"title": "Home"}, URL: "/", Path: "index.md"},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(results).To(HaveLen(1))
		var html interface{}
		switch m := results[0].(type) {
		case *ordered.Map:
			html = m.Get("html")
		case map[string]interface{}:
			html = m["html"]
		}
		Expect(html).To(Equal("<p>x</p>|node=Home|next=Home"))
	})

	It("still takes a return with only html (guard)", func() {
		rt := newRuntime(`export const runtime = "node";
export default function (alloy) {
  alloy.hook("onPageRendered", {}, (page) => ({ html: page.html + "!" }));
}
`)
		m := call(rt, "onPageRendered",
			plugin.HookRenderedPayload{HTML: "<p>x</p>", FrontMatter: frontMatter(3), URL: "/a/", Path: "a.md"})
		Expect(m.Keys()).To(Equal([]string{"html"}))
		Expect(m.Get("html")).To(Equal("<p>x</p>!"))
	})

	// Only the three per-page hooks are covered. On any other hook a key
	// named frontMatter is data like any other, and it comes back.
	It("keeps a frontMatter key in a data hook's result (guard)", func() {
		rt := newRuntime(hooksJS)
		m := call(rt, "onDataFetched", map[string]interface{}{"nav": "main"})
		Expect(m.Keys()).To(Equal([]string{"frontMatter", "nav"}))
		Expect(object(m.Get("frontMatter")).Get("kept")).To(Equal(true))
	})

	// onContentLoaded can change a page's front matter, so it comes back.
	It("keeps each page's frontMatter in onContentLoaded's result (guard)", func() {
		rt := newRuntime(hooksJS)
		result, err := rt.CallHook("onContentLoaded", []interface{}{
			map[string]interface{}{"path": "a.md", "frontMatter": map[string]interface{}{"title": "A"}},
		})
		Expect(err).NotTo(HaveOccurred())
		pages, ok := result.([]interface{})
		Expect(ok).To(BeTrue(), "onContentLoaded gives back a list, got %T", result)
		Expect(pages).To(HaveLen(1))
		fm := object(object(pages[0]).Get("frontMatter"))
		Expect(fm.Get("title")).To(Equal("A"))
		Expect(fm.Get("added")).To(Equal("yes"))
	})
})
