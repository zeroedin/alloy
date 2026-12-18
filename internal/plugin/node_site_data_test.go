//go:build !windows

package plugin_test

import (
	"fmt"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/ordered"
	"github.com/zeroedin/alloy/internal/plugin"
)

// ── A Node plugin reads site data as alloy.data (issue #1509) ─────────────
// A plugin without Node reads the site's data as alloy.data: the same data
// templates read as site.data (issue #339). In a Node plugin alloy.data was
// undefined: NodeRuntime.SetSiteData did nothing.
//
// The rule: a Node plugin gets alloy.data too, in every Node process Alloy
// runs it in. It holds what SetSiteData was last given, and it is frozen at
// every level, so a plugin can't change what later calls read.
//
// See PLAN.md → "A Node plugin reads site data as alloy.data (issue #1509)".
var _ = Describe("A Node plugin reads site data as alloy.data (issue #1509)", func() {
	// The plugin reads alloy.data.nav in a filter, a shortcode and a hook.
	// "atLoad" gives what alloy.data was while the plugin loaded, "missing"
	// reads a key the data doesn't have, and "change" tries to change the
	// data and gives the name of the error it gets.
	const pluginJS = `export const runtime = "node";
let atLoad = "not loaded";
export default function (alloy) {
  atLoad = typeof alloy.data;
  alloy.filter("title", (s) => s + ":" + alloy.data.nav.title);
  alloy.shortcode("title", () => "sc:" + alloy.data.nav.title);
  alloy.hook("onPageRendered", {}, (page) => ({ html: page.html + ":" + alloy.data.nav.title }));
  alloy.filter("atLoad", () => atLoad);
  alloy.filter("missing", () => String(alloy.data.nope));
  alloy.filter("read", () => [alloy.data.nav.title, alloy.data.nav.items.length, String(alloy.data.added)].join("/"));
  alloy.filter("change", (how) => {
    try {
      if (how === "add a key") alloy.data.added = 1;
      if (how === "change a nested value") alloy.data.nav.title = "changed";
      if (how === "add to a nested list") alloy.data.nav.items.push("x");
      return "changed";
    } catch (e) {
      return e.constructor.name;
    }
  });
}
`

	siteData := func(title string) map[string]interface{} {
		return map[string]interface{}{
			"nav": map[string]interface{}{"title": title, "items": []interface{}{"a", "b"}},
		}
	}

	newRuntime := func() *plugin.NodeRuntime {
		GinkgoHelper()
		if plugin.CheckNodeAvailable() != nil {
			Skip("node is not installed")
		}
		dir := GinkgoT().TempDir()
		plugin.ResetStalePIDCleanup(dir)
		path := filepath.Join(dir, "data.js")
		Expect(os.WriteFile(path, []byte(pluginJS), 0o644)).To(Succeed())
		rt := plugin.NewNodeRuntime()
		rt.SetProjectRoot(dir)
		DeferCleanup(rt.Close)
		Expect(rt.EvalFile(path)).To(Succeed())
		return rt
	}

	filter := func(rt *plugin.NodeRuntime, name string, input interface{}) interface{} {
		GinkgoHelper()
		out, err := rt.CallFilter(name, input)
		Expect(err).NotTo(HaveOccurred())
		return out
	}

	// batch runs onPageRendered for n pages, as a build does, and returns
	// each page's html.
	batch := func(rt *plugin.NodeRuntime, n int) []interface{} {
		GinkgoHelper()
		payloads := make([]interface{}, n)
		for i := range payloads {
			payloads[i] = plugin.HookRenderedPayload{
				HTML: fmt.Sprint(i), FrontMatter: map[string]interface{}{}, URL: "/a/", Path: "a.md",
			}
		}
		results, err := rt.BatchCallHook("onPageRendered", payloads, nil)
		Expect(err).NotTo(HaveOccurred())
		html := make([]interface{}, len(results))
		for i, result := range results {
			m, ok := result.(*ordered.Map)
			Expect(ok).To(BeTrue(), "a hook's object result must be an *ordered.Map, got %T", result)
			html[i] = m.Get("html")
		}
		return html
	}

	// want returns the html of n pages that read title.
	want := func(n int, title string) []interface{} {
		html := make([]interface{}, n)
		for i := range html {
			html[i] = fmt.Sprintf("%d:%s", i, title)
		}
		return html
	}

	It("gives a filter, a shortcode and a hook the site data", func() {
		rt := newRuntime()
		Expect(rt.SetSiteData(siteData("Main"))).To(Succeed())

		Expect(filter(rt, "title", "x")).To(Equal("x:Main"))
		sc, err := rt.CallShortcode("title", nil, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(sc).To(Equal("sc:Main"))
		Expect(batch(rt, 1)).To(Equal(want(1, "Main")))
	})

	// A build runs onPageRendered on a pool of Node processes. Alloy starts
	// them while it loads the site, so they can be ready before the data is
	// set or after it.
	It("gives every Node process the data, when the pool starts before the data is set", func() {
		rt := newRuntime()
		Expect(rt.PrepareWorkerPool(4)).To(Succeed())
		Expect(rt.SetSiteData(siteData("Main"))).To(Succeed())
		Expect(batch(rt, 12)).To(Equal(want(12, "Main")))
	})

	It("gives every Node process the data, when the pool starts after the data is set", func() {
		rt := newRuntime()
		Expect(rt.SetSiteData(siteData("Main"))).To(Succeed())
		Expect(rt.PrepareWorkerPool(4)).To(Succeed())
		Expect(batch(rt, 12)).To(Equal(want(12, "Main")))
	})

	// alloy dev sets the data again after a data file changes.
	It("gives every Node process the new data when it is set again", func() {
		rt := newRuntime()
		Expect(rt.PrepareWorkerPool(4)).To(Succeed())
		Expect(rt.SetSiteData(siteData("Main"))).To(Succeed())
		Expect(batch(rt, 12)).To(Equal(want(12, "Main")), "sanity: the first data arrives")

		Expect(rt.SetSiteData(siteData("Edited"))).To(Succeed())
		Expect(filter(rt, "title", "x")).To(Equal("x:Edited"))
		Expect(batch(rt, 12)).To(Equal(want(12, "Edited")))
	})

	// onFileChanged can ask for a restart (restart: true), which starts a
	// new Node process.
	It("still gives the data after a restart", func() {
		rt := newRuntime()
		Expect(rt.SetSiteData(siteData("Main"))).To(Succeed())
		Expect(rt.Restart()).To(Succeed())
		Expect(filter(rt, "title", "x")).To(Equal("x:Main"))
	})

	It("reads a key the data doesn't have as undefined", func() {
		rt := newRuntime()
		Expect(rt.SetSiteData(siteData("Main"))).To(Succeed())
		Expect(filter(rt, "missing", "x")).To(Equal("undefined"))
	})

	for _, how := range []string{"add a key", "change a nested value", "add to a nested list"} {
		how := how
		It("doesn't let a plugin "+how, func() {
			rt := newRuntime()
			Expect(rt.SetSiteData(siteData("Main"))).To(Succeed())
			Expect(filter(rt, "read", "x")).To(Equal("Main/2/undefined"), "sanity: the data arrives")

			Expect(filter(rt, "change", how)).To(Equal("TypeError"),
				"alloy.data is frozen at every level: to %s must throw", how)
			Expect(filter(rt, "read", "x")).To(Equal("Main/2/undefined"), "the data is as it was")
		})
	}

	// The data is set after the plugin loads, so it isn't there yet while
	// the plugin's default export runs, as for a plugin without Node.
	It("has no alloy.data while the plugin loads (guard)", func() {
		rt := newRuntime()
		Expect(rt.SetSiteData(siteData("Main"))).To(Succeed())
		Expect(filter(rt, "atLoad", "x")).To(Equal("undefined"))
	})
})
