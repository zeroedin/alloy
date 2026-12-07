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
	"runtime"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// ── alloy dev rebuilds with the plugins as last loaded (issue #1474) ───────
// alloy dev loaded the plugins once, at startup, into the state its
// incremental rebuilds reuse. A plugin edit runs a full rebuild, which loads
// the plugins afresh, so the page shows the new plugin. But the next content
// edit ran an incremental rebuild with the startup plugins, and the old
// plugin came back. A plugin that was broken at startup was missing from
// that state, so after it was fixed, the next content edit rendered without
// it again.
//
// The rule: in alloy dev, every rebuild uses the plugins as they were last
// loaded. After a full rebuild loads the plugins afresh, incremental
// rebuilds use those, and the plugins they replace are closed, Node
// processes included. Each plugin alloy dev loads gets onDevServerStart once,
// so a reloaded plugin starts from the same state as at startup. Ctrl-C
// stops alloy dev promptly, even while a plugin's load never finishes.
// A reload that fails is reported like a failed rebuild, and retried.
//
// This drives the real binary: the reused state lives in the alloy dev
// command.
//
// See PLAN.md → "Incremental Builds — Dev Mode Only" → "alloy dev rebuilds
// with the plugins as last loaded (issue #1474)".
var _ = Describe("alloy dev after a plugin edit (issue #1474)", func() {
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

	newSite := func(index string) string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", index)
		write(root, "content/other.md", "---\ntitle: Other\n---\nother\n")
		write(root, "package.json", `{"type": "module"}`)
		return root
	}

	freePort := func() int {
		GinkgoHelper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		defer ln.Close()
		return ln.Addr().(*net.TCPAddr).Port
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

	type running struct {
		root    string
		base    string
		out     *gbytes.Buffer
		session *gexec.Session
	}

	// dev starts alloy dev, then waits until the watcher reports a change,
	// so the writes under test aren't missed.
	dev := func(root string) running {
		GinkgoHelper()
		out := gbytes.NewBuffer()
		cmd := exec.Command(binary, "dev", "--port", fmt.Sprint(freePort()))
		cmd.Dir = root
		session, err := gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
		port := regexp.MustCompile(`Serving at http://localhost:(\d+)`).FindSubmatch(out.Contents())[1]
		r := running{root: root, base: "http://localhost:" + string(port), out: out, session: session}
		Eventually(func() bool {
			write(root, "content/other.md", "---\ntitle: Other\n---\nother\n")
			return strings.Contains(string(out.Contents()), "rebuilding")
		}, 15*time.Second, 250*time.Millisecond).Should(BeTrue(),
			"the watcher must report a change before the test writes its input")
		return r
	}

	// page waits until / contains want, writing nothing.
	page := func(r running, want string) string {
		GinkgoHelper()
		var body string
		Eventually(func() string { body = get(r.base + "/"); return body }, 30*time.Second, 200*time.Millisecond).
			Should(ContainSubstring(want), "output so far:\n%s", r.out.Contents())
		return body
	}

	mark := func(prefix string) string {
		return `export default function(alloy) { alloy.filter("mark", (s) => "` + prefix + `-" + s); }` + "\n"
	}

	It("keeps an edited plugin's filter after a content edit", func() {
		root := newSite("---\ntitle: Home\n---\nv1 {{ \"x\" | mark }}\n")
		write(root, "plugins/mark.js", mark("OLD"))
		r := dev(root)
		page(r, "OLD-x")

		write(root, "plugins/mark.js", mark("NEW"))
		page(r, "NEW-x") // a plugin edit runs a full rebuild

		write(root, "content/index.md", "---\ntitle: Home\n---\nv2 {{ \"x\" | mark }}\n")
		body := page(r, "v2") // a content edit runs an incremental rebuild
		Expect(body).To(ContainSubstring("NEW-x"),
			"an incremental rebuild must use the plugin as last loaded, not as at startup")
	})

	It("keeps a plugin that was broken at startup after it's fixed and a page is edited", func() {
		hook := `export default function(alloy) {
  alloy.hook("onPageRendered", {}, (page) => { page.html += "HOOKED"; return page; });
}
`
		root := newSite("---\ntitle: Home\n---\nv1\n")
		write(root, "plugins/hook.js", hook+"oops(\n")
		r := dev(root)

		write(root, "plugins/hook.js", hook)
		page(r, "HOOKED") // fixed: the full rebuild loads it

		write(root, "content/index.md", "---\ntitle: Home\n---\nv2\n")
		body := page(r, "v2")
		Expect(body).To(ContainSubstring("HOOKED"),
			"a plugin fixed after startup must stay loaded for incremental rebuilds")
	})

	// started records, at module level, the plugin's version and how many
	// times onDevServerStart ran on this copy of it; the filter prints it.
	started := func(version string) string {
		return `let seen = "none", calls = 0;
export default function(alloy) {
  alloy.hook("onDevServerStart", {}, () => { seen = "` + version + `"; calls++; });
  alloy.filter("started", () => "S:" + seen + ":" + calls);
}
`
	}

	It("runs onDevServerStart once on a reloaded plugin", func() {
		// A full rebuild renders with its own copies of the plugins, which
		// onDevServerStart never runs on; a content edit afterwards renders
		// with alloy dev's copies.
		root := newSite("---\ntitle: Home\n---\nv1 {{ \"x\" | started }}\n")
		write(root, "plugins/started.js", started("one"))
		r := dev(root)

		write(root, "content/index.md", "---\ntitle: Home\n---\nv2 {{ \"x\" | started }}\n")
		page(r, "S:one:1") // alloy dev's own copy, which got onDevServerStart

		// The plugin edit runs a full rebuild, which renders with copies
		// onDevServerStart never ran on.
		write(root, "plugins/started.js", started("two"))
		page(r, "S:none:0")

		// A content edit then renders with alloy dev's reloaded copy.
		write(root, "content/index.md", "---\ntitle: Home\n---\nedited {{ \"x\" | started }}\n")
		Expect(page(r, "edited S:")).To(ContainSubstring("S:two:1"),
			"a reloaded plugin gets onDevServerStart once, as at startup")
	})

	// late registers its filter inside onDevServerStart, so only plugin
	// copies that got the hook have it.
	late := func(version string) string {
		return `export default function(alloy) {
  alloy.hook("onDevServerStart", {}, () => { alloy.filter("lateMark", (s) => "` + version + `-" + s); });
}
`
	}
	// useLate edits the page to use lateMark, then waits for it to render.
	useLate := func(r running, want string) {
		GinkgoHelper()
		write(r.root, "content/index.md", "---\ntitle: Home\n---\nlate {{ \"x\" | lateMark }}\n")
		Expect(page(r, "late "+want)).To(ContainSubstring(want),
			"a filter a plugin registers in onDevServerStart must render")
	}

	It("keeps a filter a plugin registers in onDevServerStart after a reload", func() {
		// The page starts without the filter: a full rebuild renders with
		// copies that never get onDevServerStart, so it can't use it.
		root := newSite("---\ntitle: Home\n---\nv1\n")
		write(root, "plugins/late.js", late("L1"))
		r := dev(root)

		write(root, "plugins/late.js", late("L2"))
		Eventually(r.out, 30*time.Second).Should(gbytes.Say(`rebuild complete\n`),
			"the plugin edit runs a full rebuild")
		useLate(r, "L2-x")
	})

	// Whatever a plugin registers inside onDevServerStart works in the
	// rebuilds that follow: a filter, a shortcode or a hook, for a JS plugin
	// with or without Node, at startup and after a reload. A full rebuild's
	// own copies never get the hook, so each page starts without it.
	lateAll := func(node bool, version string) string {
		src := `export default function(alloy) {
  alloy.hook("onDevServerStart", {}, () => {
    alloy.filter("lateF", (s) => "` + version + `-F-" + s);
    alloy.shortcode("lateS", () => "` + version + `-S");
    alloy.hook("onPageRendered", {}, (page) => { page.html += "` + version + `-H"; return page; });
  });
}
`
		if node {
			src = "export const runtime = \"node\";\n" + src
		}
		return src
	}
	for _, kind := range []struct {
		name string
		node bool
	}{{"a JS plugin without Node", false}, {"a Node plugin", true}} {
		for _, what := range []struct {
			name, page, want string
		}{
			{"filter", `late {{ "x" | lateF }}`, "-F-x"},
			{"shortcode", `late {% lateS %}`, "-S"},
			{"hook", `late`, "-H"},
		} {
			for _, reload := range []bool{false, true} {
				kind, what, reload := kind, what, reload
				when := "after startup"
				if reload {
					when = "after a reload"
				}
				It("runs a "+what.name+" "+kind.name+" registers in onDevServerStart, "+when, func() {
					if kind.node {
						if _, err := exec.LookPath("node"); err != nil {
							Skip("node is not installed")
						}
					}
					root := newSite("---\ntitle: Home\n---\nv1\n")
					write(root, "plugins/late.js", lateAll(kind.node, "L1"))
					r := dev(root)
					version := "L1"
					if reload {
						version = "L2"
						write(root, "plugins/late.js", lateAll(kind.node, "L2"))
						Eventually(r.out, 30*time.Second).Should(gbytes.Say(`rebuild complete\n`),
							"the plugin edit runs a full rebuild")
					}
					write(root, "content/index.md", "---\ntitle: Home\n---\n"+what.page+"\n")
					Expect(page(r, "late")).To(ContainSubstring(version+what.want),
						"a %s registered inside onDevServerStart must work in the rebuilds that follow", what.name)
				})
			}
		}
	}

	// Wiring in what onDevServerStart registered must not wire a plugin's
	// load-time hooks in a second time: each still runs once per page.
	for _, kind := range []struct {
		name string
		node bool
	}{{"a JS plugin without Node", false}, {"a Node plugin", true}} {
		for _, reload := range []bool{false, true} {
			kind, reload := kind, reload
			when := "after startup"
			if reload {
				when = "after a reload"
			}
			It("runs a hook "+kind.name+" registers when it loads once per page, "+when, func() {
				if kind.node {
					if _, err := exec.LookPath("node"); err != nil {
						Skip("node is not installed")
					}
				}
				once := func(version string) string {
					src := `export default function(alloy) {
  alloy.hook("onDevServerStart", {}, () => {});
  alloy.hook("onPageRendered", {}, (page) => { page.html += "` + version + `-ONCE"; return page; });
}
`
					if kind.node {
						src = "export const runtime = \"node\";\n" + src
					}
					return src
				}
				root := newSite("---\ntitle: Home\n---\nv1\n")
				write(root, "plugins/once.js", once("O1"))
				r := dev(root)
				version := "O1"
				if reload {
					version = "O2"
					write(root, "plugins/once.js", once("O2"))
					Eventually(r.out, 30*time.Second).Should(gbytes.Say(`rebuild complete\n`),
						"the plugin edit runs a full rebuild")
				}
				write(root, "content/index.md", "---\ntitle: Home\n---\nedited\n")
				body := page(r, "edited")
				Expect(strings.Count(body, version+"-ONCE")).To(Equal(1),
					"a hook the plugin registered when it loaded must run once per page, not once per wiring:\n%s", body)
			})
		}
	}

	// A hook that runs past the plugin timeout keeps running inside alloy,
	// after the rebuild that called it has finished. Ctrl-C must still end
	// alloy dev cleanly while it does.
	It("exits cleanly on Ctrl-C while a timed-out hook still runs after its rebuild", func() {
		root := newSite("---\ntitle: Home\n---\nv1\n")
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\nplugins:\n  timeout: 500\n")
		// The hook spins for a minute on a page that says SLOW.
		write(root, "plugins/slow.js", `export default function(alloy) {
  alloy.hook("onPageRendered", {}, (page) => {
    if (page.html.includes("SLOW")) { console.log("HOOK-ENTERED"); const end = Date.now() + 60000; while (Date.now() < end) {} }
    return page;
  });
}
`)
		r := dev(root)
		DeferCleanup(r.session.Kill)

		write(root, "content/index.md", "---\ntitle: Home\n---\nSLOW\n")
		Eventually(r.out, 30*time.Second).Should(gbytes.Say("HOOK-ENTERED"),
			"sanity: the page edit's rebuild runs the slow hook")
		Eventually(r.out, 30*time.Second).Should(gbytes.Say(`rebuild (complete|failed)`),
			"sanity: the rebuild finishes once the hook times out, while the hook still runs")

		r.session.Interrupt()
		Eventually(r.session, 10*time.Second).Should(gexec.Exit(0),
			"Ctrl-C must end alloy dev cleanly while a timed-out hook still runs:\n%s", r.out.Contents())
		Expect(string(r.out.Contents())).NotTo(ContainSubstring("panic"))
	})

	It("has a filter a plugin registers in onDevServerStart after startup (guard)", func() {
		root := newSite("---\ntitle: Home\n---\nv1\n")
		write(root, "plugins/late.js", late("L1"))
		r := dev(root)
		useLate(r, "L1-x")
	})

	It("runs onDevServerStart once on the plugins alloy dev starts with (guard)", func() {
		root := newSite("---\ntitle: Home\n---\nv1 {{ \"x\" | started }}\n")
		write(root, "plugins/started.js", started("one"))
		r := dev(root)

		write(root, "content/index.md", "---\ntitle: Home\n---\nv2 {{ \"x\" | started }}\n")
		Expect(page(r, "v2")).To(ContainSubstring("S:one:1"))
	})

	It("keeps an unchanged plugin's output after a content edit (guard)", func() {
		root := newSite("---\ntitle: Home\n---\nv1 {{ \"x\" | mark }}\n")
		write(root, "plugins/mark.js", mark("SAME"))
		r := dev(root)
		page(r, "SAME-x")

		write(root, "content/index.md", "---\ntitle: Home\n---\nv2 {{ \"x\" | mark }}\n")
		Expect(page(r, "v2")).To(ContainSubstring("SAME-x"))
	})

	needsNode := func() {
		if runtime.GOOS != "linux" {
			Skip("reads /proc")
		}
		if _, err := exec.LookPath("node"); err != nil {
			Skip("node is not installed")
		}
	}

	// While a file named hold exists, each load of this plugin leaves a mark
	// in loads/, and a load past the number in hold waits until a file named
	// release exists. That holds a plugin load open on demand.
	holding := func(version string) string {
		return `import fs from "node:fs";
import path from "node:path";
export const runtime = "node";
const hold = path.join(process.cwd(), "hold");
if (fs.existsSync(hold)) {
  const loads = path.join(process.cwd(), "loads");
  fs.mkdirSync(loads, { recursive: true });
  fs.writeFileSync(path.join(loads, process.pid + "-" + Date.now() + "-" + Math.random()), "");
  if (fs.readdirSync(loads).length > Number(fs.readFileSync(hold, "utf8"))) {
    await new Promise((done) => {
      const t = setInterval(() => {
        if (fs.existsSync(path.join(process.cwd(), "release"))) { clearInterval(t); done(); }
      }, 20);
    });
  }
}
export default function(alloy) { alloy.filter("mark", (s) => "` + version + `-" + s); }
`
	}

	// holdLoad starts alloy dev with the holding plugin, then edits it so
	// that load number held+1 waits: the plugin edit's full rebuild loads it
	// first, then the reload after it. It returns once that load has begun.
	holdLoad := func(held int) running {
		GinkgoHelper()
		root := newSite("---\ntitle: Home\n---\nv1 {{ \"x\" | mark }}\n")
		write(root, "plugins/mark.js", holding("H1"))
		r := dev(root)
		page(r, "H1-x")

		write(root, "hold", fmt.Sprint(held))
		write(root, "plugins/mark.js", holding("H2"))
		Eventually(func() int {
			entries, _ := os.ReadDir(filepath.Join(root, "loads"))
			return len(entries)
		}, 30*time.Second, 50*time.Millisecond).Should(BeNumerically(">", held),
			"the held load must begin:\n%s", r.out.Contents())
		return r
	}

	// expectNothingLeft checks that no bridge script or Node process from
	// this project's .alloy folder is left after alloy dev exits.
	expectNothingLeft := func(root string) {
		GinkgoHelper()
		alloyDir := filepath.Join(root, ".alloy")
		Eventually(func() []string {
			left, _ := filepath.Glob(filepath.Join(alloyDir, "bridge-*.mjs"))
			return left
		}, 10*time.Second, 100*time.Millisecond).Should(BeEmpty(),
			"every registry is closed at exit, the one the reload made included")
		Eventually(func() []string {
			var left []string
			procs, _ := filepath.Glob("/proc/[0-9]*/cmdline")
			for _, p := range procs {
				raw, err := os.ReadFile(p)
				if err != nil || len(raw) == 0 {
					continue
				}
				args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
				if strings.HasPrefix(args[len(args)-1], alloyDir+string(filepath.Separator)) {
					left = append(left, p)
				}
			}
			return left
		}, 10*time.Second, 100*time.Millisecond).Should(BeEmpty(), "no Node process is left running")
	}

	It("leaves no Node process or bridge script behind when it exits during a reload", func() {
		needsNode()
		// The full rebuild's load goes through (1 allowed); the reload's waits.
		r := holdLoad(1)

		// Release the held load only once shutdown has begun, so the exit
		// happens during the reload.
		r.session.Interrupt()
		Eventually(r.out, 10*time.Second).Should(gbytes.Say("Shutting down"))
		write(r.root, "release", "")
		Eventually(r.session, 30*time.Second).Should(gexec.Exit(), "alloy dev must exit")
		expectNothingLeft(r.root)
	})

	// A plugin load that never finishes must not keep alloy dev from
	// exiting: Ctrl-C stops it, and alloy dev exits promptly, leaving
	// nothing behind.
	for _, c := range []struct {
		where string
		held  int
	}{
		{"a full rebuild", 0},
		{"the reload after a full rebuild", 1},
	} {
		c := c
		It("exits on Ctrl-C while a plugin load in "+c.where+" never finishes", func() {
			needsNode()
			r := holdLoad(c.held)
			// The held load is never released by the spec. Release it at
			// cleanup, so a Node process a failed run leaves behind can end.
			DeferCleanup(func() {
				write(r.root, "release", "")
				r.session.Kill()
			})

			r.session.Interrupt()
			Eventually(r.session, 10*time.Second).Should(gexec.Exit(),
				"Ctrl-C must stop a plugin load that never finishes, and alloy dev must exit:\n%s", r.out.Contents())
			expectNothingLeft(r.root)
		})
	}

	// waitStuck waits until one rebuild has been running, with no other
	// rebuild starting or ending, for a second. The warm-up rebuilds take
	// milliseconds, so a rebuild that runs that long is the one under test.
	waitStuck := func(r running) {
		GinkgoHelper()
		count := func(s string) int { return strings.Count(string(r.out.Contents()), s) }
		var last string
		var since time.Time
		Eventually(func() bool {
			started, ended := count("rebuilding"), count("rebuild complete")+count("rebuild failed")
			if key := fmt.Sprint(started, "/", ended); key != last {
				last, since = key, time.Now()
			}
			return started == ended+1 && time.Since(since) >= time.Second
		}, 30*time.Second, 100*time.Millisecond).Should(BeTrue(),
			"sanity: the plugin edit's rebuild is stuck loading the plugin:\n%s", r.out.Contents())
	}

	// A plugin that runs inside alloy, a JS plugin without Node or a .wasm
	// plugin, has no process to stop. Ctrl-C must still end alloy dev
	// promptly when its load never finishes.
	for _, c := range []struct {
		kind, file   string
		ok, loops    string
		filterOutput string
		// entered is what the looping load prints once it runs, or "" when
		// it can't print: a .wasm module with no imports.
		entered string
	}{
		{
			kind: "a JS plugin that runs without Node", file: "plugins/mark.js",
			ok:           `export default function(alloy) { alloy.filter("mark", (s) => "Q1-" + s); }` + "\n",
			loops:        "console.log(\"LOAD-ENTERED\");\nwhile (true) {}\n" + `export default function(alloy) { alloy.filter("mark", (s) => "Q2-" + s); }` + "\n",
			filterOutput: "Q1-x",
			entered:      "LOAD-ENTERED",
		},
		{
			kind: "a .wasm plugin", file: "plugins/lib.wasm",
			// Exports memory and alloc(i32) -> i32.
			ok: "\x00asm\x01\x00\x00\x00" +
				"\x01\x06\x01\x60\x01\x7f\x01\x7f" +
				"\x03\x02\x01\x00" +
				"\x05\x03\x01\x00\x01" +
				"\x07\x12\x02\x06memory\x02\x00\x05alloc\x00\x00" +
				"\x0a\x06\x01\x04\x00\x41\x00\x0b",
			// The same, plus a start function that loops forever.
			loops: "\x00asm\x01\x00\x00\x00" +
				"\x01\x09\x02\x60\x01\x7f\x01\x7f\x60\x00\x00" +
				"\x03\x03\x02\x00\x01" +
				"\x05\x03\x01\x00\x01" +
				"\x07\x12\x02\x06memory\x02\x00\x05alloc\x00\x00" +
				"\x08\x01\x01" +
				"\x0a\x0e\x02\x04\x00\x41\x00\x0b\x07\x00\x03\x40\x0c\x00\x0b\x0b",
		},
	} {
		c := c
		It("exits on Ctrl-C while the load of "+c.kind+" in a full rebuild never finishes", func() {
			index := "---\ntitle: Home\n---\nv1\n"
			if c.filterOutput != "" {
				index = "---\ntitle: Home\n---\nv1 {{ \"x\" | mark }}\n"
			}
			root := newSite(index)
			write(root, c.file, c.ok)
			r := dev(root)
			if c.filterOutput != "" {
				page(r, c.filterOutput)
			}
			DeferCleanup(r.session.Kill)

			write(root, c.file, c.loops)
			if c.entered != "" {
				Eventually(r.out, 30*time.Second).Should(gbytes.Say(c.entered),
					"sanity: the plugin edit's rebuild is running the looping load")
			} else {
				waitStuck(r)
			}

			r.session.Interrupt()
			Eventually(r.session, 10*time.Second).Should(gexec.Exit(0),
				"Ctrl-C must end alloy dev cleanly even while an in-process plugin's load never finishes:\n%s", r.out.Contents())
			Expect(string(r.out.Contents())).NotTo(ContainSubstring("panic"))
		})
	}

	// Shutdown stops the in-process plugins a second after Ctrl-C. A hook
	// that is still running then ends with "plugin stopped", and alloy dev
	// exits cleanly, with no panic.
	It("exits cleanly on Ctrl-C while a JS plugin's hook runs without Node for more than a second", func() {
		root := newSite("---\ntitle: Home\n---\nv1\n")
		// The hook spins for a minute on a page that says SLOW.
		write(root, "plugins/slow.js", `export default function(alloy) {
  alloy.hook("onPageRendered", {}, (page) => {
    if (page.html.includes("SLOW")) { console.log("HOOK-ENTERED"); const end = Date.now() + 60000; while (Date.now() < end) {} }
    return { html: page.html };
  });
}
`)
		r := dev(root)
		DeferCleanup(r.session.Kill)

		write(root, "content/index.md", "---\ntitle: Home\n---\nSLOW\n")
		Eventually(r.out, 30*time.Second).Should(gbytes.Say("HOOK-ENTERED"),
			"sanity: the page edit's rebuild is running the slow hook")

		r.session.Interrupt()
		Eventually(r.session, 10*time.Second).Should(gexec.Exit(),
			"Ctrl-C must end alloy dev while a hook runs:\n%s", r.out.Contents())
		Expect(r.session.ExitCode()).To(Equal(0),
			"stopping a running hook at exit is a clean exit, not a crash:\n%s", r.out.Contents())
		Expect(string(r.out.Contents())).NotTo(ContainSubstring("panic"))
	})

	// A .wasm filter that loops forever is stopped like a QuickJS one. The
	// module exports memory, alloc and spin(ptr, len) -> i64, which loops.
	// It can't print, so the spec waits for a rebuild stuck for a second.
	It("exits cleanly on Ctrl-C while a .wasm plugin's filter call loops forever", func() {
		const spinFilter = "\x00\x61\x73\x6d\x01\x00\x00\x00\x01\x0c\x02\x60\x01\x7f\x01\x7f\x60\x02\x7f\x7f\x01\x7e\x03\x03\x02\x00\x01\x05\x03\x01\x00\x01\x07\x19\x03\x06\x6d\x65\x6d\x6f\x72\x79\x02\x00\x05\x61\x6c\x6c\x6f\x63\x00\x00\x04\x73\x70\x69\x6e\x00\x01\x0a\x19\x02\x04\x00\x41\x00\x0b\x12\x00\x41\xe8\xfb\x03\x41\x01\x3a\x00\x00\x03\x40\x0c\x00\x0b\x42\x00\x0b"
		root := newSite("---\ntitle: Home\n---\nv1\n")
		write(root, "plugins/spin.wasm", spinFilter)
		r := dev(root)
		DeferCleanup(r.session.Kill)

		write(root, "content/index.md", "---\ntitle: Home\n---\nv2 {{ \"x\" | spin }}\n")
		waitStuck(r)

		r.session.Interrupt()
		Eventually(r.session, 10*time.Second).Should(gexec.Exit(0),
			"Ctrl-C must end alloy dev cleanly while a .wasm filter call loops:\n%s", r.out.Contents())
		Expect(string(r.out.Contents())).NotTo(ContainSubstring("panic"))
	})

	It("exits on Ctrl-C while the loads of two plugins in a full rebuild never finish", func() {
		// Stopping the first stuck load lets the rebuild go on to the next
		// plugin, whose load starts a new Node process and waits too. Ctrl-C
		// must stop that one as well.
		needsNode()
		second := func(version string) string {
			return strings.Replace(holding(version), `"mark"`, `"markb"`, 1)
		}
		root := newSite("---\ntitle: Home\n---\nv1 {{ \"x\" | mark }} {{ \"x\" | markb }}\n")
		write(root, "plugins/a.js", holding("A1"))
		write(root, "plugins/b.js", second("B1"))
		r := dev(root)
		page(r, "A1-x B1-x")
		DeferCleanup(func() {
			write(root, "release", "")
			r.session.Kill()
		})

		// Every load waits from here on. The plugin edit runs a full
		// rebuild, which loads both plugins.
		loads := func() int {
			entries, _ := os.ReadDir(filepath.Join(root, "loads"))
			return len(entries)
		}
		write(root, "hold", "0")
		write(root, "plugins/a.js", holding("A2"))
		Eventually(loads, 30*time.Second, 50*time.Millisecond).Should(BeNumerically(">=", 1),
			"the first held load must begin:\n%s", r.out.Contents())

		r.session.Interrupt()
		Eventually(r.session, 10*time.Second).Should(gexec.Exit(),
			"Ctrl-C must stop every plugin load that never finishes, and alloy dev must exit:\n%s", r.out.Contents())
		// No check that the second plugin's load began: shutdown can stop
		// its Node process before the plugin runs. Without 4e0bfa6, this
		// spec hangs.
		expectNothingLeft(root)
	})

	// When the reload after a successful full rebuild fails, alloy dev
	// treats it as a failed rebuild: the overlay shows why, and the next
	// change runs a full rebuild, which reloads the plugins again. It never
	// goes on with the plugins the full rebuild replaced.
	It("reports a failed plugin reload and reloads on the next change", func() {
		if _, err := exec.LookPath("node"); err != nil {
			Skip("node is not installed")
		}
		// While a file named break exists, onDevServerStart breaks the
		// external data file extra.json. Only the reload runs that hook,
		// after the full rebuild has read the file, so the full rebuild
		// succeeds and the reload fails. The watcher doesn't watch
		// extra.json, so breaking or fixing it starts no rebuild.
		breaking := func(version string) string {
			return `import fs from "node:fs";
export const runtime = "node";
export default function(alloy) {
  alloy.hook("onDevServerStart", {}, () => {
    if (fs.existsSync("break")) fs.writeFileSync("extra.json", "{ not json");
  });
  alloy.filter("mark", (s) => "` + version + `-" + s);
}
`
		}
		root := newSite("---\ntitle: Home\n---\nv1 {{ \"x\" | mark }}\n")
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\ndata:\n  files:\n    extra: extra.json\n")
		write(root, "extra.json", `{"v": 1}`)
		write(root, "plugins/mark.js", breaking("V1"))
		r := dev(root)
		page(r, "V1-x")

		write(root, "break", "")
		write(root, "plugins/mark.js", breaking("V2"))
		Eventually(func() string { b, _ := os.ReadFile(filepath.Join(root, "extra.json")); return string(b) },
			30*time.Second, 100*time.Millisecond).Should(Equal("{ not json"),
			"sanity: the reload runs onDevServerStart:\n%s", r.out.Contents())
		Expect(page(r, `id="alloy-error-overlay"`)).To(ContainSubstring("extra.json"),
			"a failed plugin reload is reported like a failed rebuild, with its cause")

		// Fix the cause, then edit a page. The rebuild must be a full one
		// that reloads the plugins; the content edit after it then renders
		// with the reloaded plugin.
		Expect(os.Remove(filepath.Join(root, "break"))).To(Succeed())
		write(root, "extra.json", `{"v": 2}`)
		write(root, "content/index.md", "---\ntitle: Home\n---\nv2 {{ \"x\" | mark }}\n")
		Expect(page(r, "v2")).To(ContainSubstring("V2-x"),
			"after a failed reload, the next rebuild must not use the plugins the full rebuild replaced")
		write(root, "content/index.md", "---\ntitle: Home\n---\nv3 {{ \"x\" | mark }}\n")
		body := page(r, "v3")
		Expect(body).To(ContainSubstring("V2-x"),
			"the next rebuild reloads the plugins, so incremental rebuilds after it use them")
		Expect(body).NotTo(ContainSubstring(`id="alloy-error-overlay"`),
			"the reload succeeded, so the overlay is cleared")
	})

	It("leaves no Node processes behind when a Node plugin is edited (guard)", func() {
		needsNode()
		nodeMark := func(prefix string) string { return "export const runtime = \"node\";\n" + mark(prefix) }
		root := newSite("---\ntitle: Home\n---\nv0 {{ \"x\" | mark }}\n")
		write(root, "plugins/mark.js", nodeMark("N0"))

		// bridges counts the Node processes running a bridge script in this
		// project's .alloy folder.
		alloyDir := filepath.Join(root, ".alloy") + string(filepath.Separator)
		bridges := func() int {
			n := 0
			procs, _ := filepath.Glob("/proc/[0-9]*/cmdline")
			for _, p := range procs {
				raw, err := os.ReadFile(p)
				if err != nil {
					continue
				}
				args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
				if strings.HasPrefix(args[len(args)-1], alloyDir) {
					n++
				}
			}
			return n
		}

		r := dev(root)
		page(r, "N0-x")
		write(root, "content/index.md", "---\ntitle: Home\n---\nv1 {{ \"x\" | mark }}\n")
		page(r, "v1")
		Eventually(bridges, 10*time.Second, 200*time.Millisecond).Should(BeNumerically(">", 0))
		time.Sleep(time.Second)
		before := bridges()

		for i := 1; i <= 3; i++ {
			write(root, "plugins/mark.js", nodeMark(fmt.Sprintf("N%d", i)))
			page(r, fmt.Sprintf("N%d-x", i))
			write(root, "content/index.md", fmt.Sprintf("---\ntitle: Home\n---\nv%d {{ \"x\" | mark }}\n", i+1))
			page(r, fmt.Sprintf("v%d", i+1))
		}
		Eventually(bridges, 10*time.Second, 200*time.Millisecond).Should(BeNumerically("<=", before),
			"the plugins a reload replaces must be closed, Node processes included")
	})
})
