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
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// ── A plugin that fails to load fails the build (issue #1468) ───────────────
// When Alloy couldn't load a plugin, it skipped it, logged a warning and
// built anyway, with exit 0: Node not installed, a syntax error, a broken
// .wasm file. The site shipped without what the plugin does. A failure only
// showed when a template used one of the plugin's filters; a hook was skipped
// silently.
//
// The rule: a plugin that fails to load fails the build, and the error names
// the file. alloy build exits 1, alloy serve stops with exit 1, and alloy dev
// shows the error in its overlay and loads the plugin once it's fixed.
//
// A file directly in plugins/ that isn't a plugin is skipped with a warning
// naming it, as before: a .js or .ts file with no default export (a helper
// another plugin imports), or a .wasm file that is valid WebAssembly but has
// no alloc export. The JavaScript engine decides what a default export is,
// not a text match: one in a comment or a string doesn't count, and
// `export { plugin as default }` does. A .js file that doesn't parse can't be
// told apart, so it fails like a plugin, and so does a default export that
// isn't a function, undefined included. Subfolders of plugins/ are never
// loaded.
//
// This drives the real binary: exit codes, alloy serve and the alloy dev
// overlay belong to the commands.
//
// See PLAN.md → "Error Handling" → "A plugin that fails to load fails the
// build (issue #1468)".
var _ = Describe("A plugin that fails to load (issue #1468)", func() {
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

	// A plugin whose only effect is a hook: when it isn't loaded, nothing
	// else fails.
	const hookOK = `export default function(alloy) {
  alloy.hook("onPageRendered", {}, (page) => { page.html += "HOOKED"; return page; });
}
`
	// The same plugin with a syntax error.
	const hookBroken = `export default function(alloy) {
  alloy.hook("onPageRendered", {}, (page) => { page.html += "HOOKED"; return page; })
  oops(
}
`
	const nodeHook = "export const runtime = \"node\";\n" + hookOK
	const nodeBroken = "export const runtime = \"node\";\n" + hookBroken

	// emptyWASM is valid WebAssembly with no exports: not a plugin.
	emptyWASM := "\x00asm\x01\x00\x00\x00"
	// trapWASM exports memory and alloc(i32) -> i32, and its start function
	// traps, so it fails to instantiate.
	trapWASM := "\x00asm\x01\x00\x00\x00" +
		"\x01\x09\x02\x60\x01\x7f\x01\x7f\x60\x00\x00" + // types: (i32)->i32, ()->()
		"\x03\x03\x02\x00\x01" + // functions: alloc, start
		"\x05\x03\x01\x00\x01" + // memory: 1 page
		"\x07\x12\x02\x06memory\x02\x00\x05alloc\x00\x00" + // exports
		"\x08\x01\x01" + // start: function 1
		"\x0a\x0a\x02\x04\x00\x41\x00\x0b\x03\x00\x00\x0b" // code: i32.const 0; unreachable

	newSite := func() string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", "---\ntitle: Home\n---\nhome\n")
		write(root, "package.json", `{"type": "module"}`)
		return root
	}

	needNode := func() {
		if _, err := exec.LookPath("node"); err != nil {
			Skip("node is not installed")
		}
	}

	// build runs alloy build and returns its exit code and output. With
	// noNode, PATH holds only an empty folder, so no node is found.
	build := func(root string, noNode bool) (int, string) {
		GinkgoHelper()
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		if noNode {
			cmd.Env = append(os.Environ(), "PATH="+GinkgoT().TempDir())
		}
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Expect(err).NotTo(HaveOccurred())
		Eventually(session, 60*time.Second).Should(gexec.Exit())
		return session.ExitCode(), string(session.Out.Contents()) + string(session.Err.Contents())
	}

	readPage := func(root string) string {
		GinkgoHelper()
		b, err := os.ReadFile(filepath.Join(root, "_site", "index.html"))
		Expect(err).NotTo(HaveOccurred())
		return string(b)
	}

	Describe("alloy build", func() {
		for _, c := range []struct {
			name, file, body, reason string
			node, noNode             bool
		}{
			{"a QuickJS plugin with a syntax error", "bad.js", hookBroken, "SyntaxError", false, false},
			{"a .ts plugin with a syntax error", "bad.ts", hookBroken, "SyntaxError", false, false},
			{"a Node plugin when Node isn't installed", "needs-node.js", nodeHook, "node", false, true},
			{"a Node plugin that fails to import", "bad.js", nodeBroken, "bad.js", true, false},
			{"a .wasm file that isn't WebAssembly", "bad.wasm", "not wasm", "invalid WASM module", false, false},
			{"a .wasm plugin with alloc that fails to instantiate", "trap.wasm", trapWASM, "unreachable", false, false},
			// export and default with other whitespace between them still
			// make a default export.
			{"a plugin with two spaces in export default and a syntax error", "spaced.js",
				strings.Replace(hookBroken, "export default", "export  default", 1), "SyntaxError", false, false},
			{"a plugin with export and default on separate lines that throws", "split.js",
				"export\ndefault function(alloy) {\n  throw new Error(\"boom on load\");\n}\n", "boom on load", false, false},
			// The JavaScript engine decides what a default export is, so the
			// other way to write one counts too.
			{"a plugin exported with export { plugin as default } that throws", "named.js",
				"function plugin(alloy) {\n  throw new Error(\"boom as default\");\n}\nexport { plugin as default };\n", "boom as default", false, false},
			// A default export after another statement on the same line.
			// The import of a missing file makes it fail to load.
			{"a Node plugin with export default after another statement on its line, that fails to import", "sameline.js",
				"import \"./missing-helper.js\";\nexport const runtime = \"node\"; export default function(alloy) {}\n", "sameline.js", true, false},
			// A default export that isn't a function is a broken plugin, not
			// a helper: only a file with no default export is a helper.
			{"a QuickJS plugin whose default export is an object", "obj.js",
				"export default {};\n", "default export must be a function", false, false},
			{"a QuickJS plugin whose default export is undefined", "undef.js",
				"export default undefined;\n", "default export must be a function", false, false},
			{"a Node plugin whose default export is a number", "num.js",
				"export const runtime = \"node\";\nexport default 42;\n", "default export must be a function", true, false},
			// A helper that runs on QuickJS and imports anything can't be
			// evaluated (QuickJS can't resolve imports), so it can't be told
			// apart from a plugin either. Helpers go in a subfolder.
			{"a QuickJS helper that imports, with no default export", "readfile.js",
				"import fs from \"node:fs\";\nexport const read = (p) => fs.readFileSync(p, \"utf8\");\n", "readfile.js", false, false},
			// A file that doesn't parse can't be told apart from a plugin.
			{"a .js file that doesn't parse, with no export default", "garbled.js",
				"export const value = ;\n", "SyntaxError", false, false},
		} {
			c := c
			It("fails on "+c.name+", naming the file", func() {
				if c.node {
					needNode()
				}
				root := newSite()
				write(root, "plugins/"+c.file, c.body)
				code, out := build(root, c.noNode)
				Expect(code).To(Equal(1), "a plugin that fails to load must fail the build:\n%s", out)
				Expect(out).To(ContainSubstring(c.file), "the error names the plugin file")
				Expect(strings.ToLower(out)).To(ContainSubstring(strings.ToLower(c.reason)), "the error says why")
			})
		}

		It("loads a plugin that works (guard)", func() {
			root := newSite()
			write(root, "plugins/ok.js", hookOK)
			code, out := build(root, false)
			Expect(code).To(Equal(0), out)
			Expect(readPage(root)).To(ContainSubstring("HOOKED"))
		})

		It("skips a .js file with no default export, with a warning naming it (guard)", func() {
			root := newSite()
			write(root, "plugins/util.js", "export const tag = (s) => \"[\" + s + \"]\";\n")
			code, out := build(root, false)
			Expect(code).To(Equal(0), "a helper isn't a plugin:\n%s", out)
			Expect(out).To(ContainSubstring("util.js"), "the warning names the file")
			Expect(readPage(root)).To(ContainSubstring("home"))
		})

		It("builds a Node plugin that imports a helper next to it (guard)", func() {
			needNode()
			root := newSite()
			write(root, "plugins/util.js", "export const tag = (s) => \"[\" + s + \"]\";\n")
			write(root, "plugins/tags.js", "import { tag } from \"./util.js\";\nexport const runtime = \"node\";\n"+
				"export default function(alloy) { alloy.filter(\"tag\", tag); }\n")
			write(root, "content/index.md", "---\ntitle: Home\n---\n{{ \"x\" | tag }}\n")
			code, out := build(root, false)
			Expect(code).To(Equal(0), out)
			Expect(readPage(root)).To(ContainSubstring("[x]"))
		})

		It("skips a Node helper that imports, with no default export, with a warning naming it (guard)", func() {
			needNode()
			root := newSite()
			write(root, "plugins/readfile.js", "import fs from \"node:fs\";\nexport const runtime = \"node\";\n"+
				"export const read = (p) => fs.readFileSync(p, \"utf8\");\n")
			code, out := build(root, false)
			Expect(code).To(Equal(0), "Node can evaluate it, and it has no default export:\n%s", out)
			Expect(out).To(ContainSubstring("readfile.js"), "the warning names the file")
		})

		It("skips a .wasm file with no alloc export, with a warning naming it (guard)", func() {
			root := newSite()
			write(root, "plugins/lib.wasm", emptyWASM)
			code, out := build(root, false)
			Expect(code).To(Equal(0), "valid WebAssembly without alloc isn't a plugin:\n%s", out)
			Expect(out).To(ContainSubstring("lib.wasm"), "the warning names the file")
		})

		It("skips a helper whose default export is commented out, with a warning naming it (guard)", func() {
			root := newSite()
			write(root, "plugins/notes.js", "/*\nexport default example\n*/\nexport const value = 1;\n")
			code, out := build(root, false)
			Expect(code).To(Equal(0), "an export default in a comment doesn't make a plugin:\n%s", out)
			Expect(out).To(ContainSubstring("notes.js"), "the warning names the file")
		})

		It("skips a helper with export default inside a string, with a warning naming it (guard)", func() {
			root := newSite()
			write(root, "plugins/docs.js", "export const usage = `\nexport default function(alloy) {}\n`;\n")
			code, out := build(root, false)
			Expect(code).To(Equal(0), "an export default in a string doesn't make a plugin:\n%s", out)
			Expect(out).To(ContainSubstring("docs.js"), "the warning names the file")
		})

		It("skips a .wasm file with no alloc export that also fails to instantiate, with a warning naming it (guard)", func() {
			// (import "env" "f" (func)): an import nothing provides, so the
			// module can't instantiate. With no alloc, it isn't a plugin.
			root := newSite()
			write(root, "plugins/needs-env.wasm",
				"\x00asm\x01\x00\x00\x00\x01\x04\x01\x60\x00\x00\x02\x09\x01\x03env\x01f\x00\x00")
			code, out := build(root, false)
			Expect(code).To(Equal(0), "valid WebAssembly without alloc isn't a plugin, even if it can't instantiate:\n%s", out)
			Expect(out).To(ContainSubstring("needs-env.wasm"), "the warning names the file")
		})

		It("never loads files in a subfolder of plugins/ (guard)", func() {
			root := newSite()
			write(root, "plugins/lib/broken.js", hookBroken)
			code, out := build(root, false)
			Expect(code).To(Equal(0), out)
			Expect(out).NotTo(ContainSubstring("broken.js"))
		})
	})

	freePort := func() int {
		GinkgoHelper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		defer ln.Close()
		return ln.Addr().(*net.TCPAddr).Port
	}

	type running struct {
		base    string
		out     *gbytes.Buffer
		session *gexec.Session
	}

	// start runs alloy dev or alloy serve and returns once it serves, or once
	// it has exited.
	start := func(command, root string) running {
		GinkgoHelper()
		out := gbytes.NewBuffer()
		cmd := exec.Command(binary, command, "--port", fmt.Sprint(freePort()))
		cmd.Dir = root
		session, err := gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		serving := regexp.MustCompile(`Serving at http://localhost:(\d+)`)
		Eventually(func() bool {
			return serving.Match(out.Contents()) || session.ExitCode() != -1
		}, 30*time.Second, 100*time.Millisecond).Should(BeTrue())
		r := running{out: out, session: session}
		if m := serving.FindSubmatch(out.Contents()); m != nil {
			r.base = "http://localhost:" + string(m[1])
		}
		return r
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

	Describe("alloy serve", func() {
		It("stops with exit code 1 when a plugin fails to load at startup", func() {
			root := newSite()
			write(root, "plugins/bad.js", hookBroken)
			r := start("serve", root)
			Eventually(r.session, 30*time.Second).Should(gexec.Exit(1),
				"alloy serve stops on a build error:\n%s", r.out.Contents())
			Expect(string(r.out.Contents())).To(ContainSubstring("bad.js"))
		})

		It("stops with exit code 1 when an edit breaks a plugin", func() {
			root := newSite()
			write(root, "plugins/myhook.js", hookOK)
			r := start("serve", root)
			Expect(r.base).NotTo(BeEmpty(), "alloy serve must start:\n%s", r.out.Contents())
			Eventually(func() string { return get(r.base + "/") }, 10*time.Second).Should(ContainSubstring("HOOKED"))

			Eventually(func() int {
				write(root, "plugins/myhook.js", hookBroken)
				return r.session.ExitCode()
			}, 30*time.Second, 500*time.Millisecond).Should(Equal(1),
				"alloy serve stops on a build error:\n%s", r.out.Contents())
			Expect(string(r.out.Contents())).To(ContainSubstring("myhook.js"))
		})
	})

	Describe("alloy dev", func() {
		overlay := `id="alloy-error-overlay"`

		It("shows the error in its overlay and loads the plugin once it's fixed", func() {
			root := newSite()
			write(root, "plugins/myhook.js", hookBroken)
			r := start("dev", root)
			Expect(r.base).NotTo(BeEmpty(), "alloy dev keeps running on a build error:\n%s", r.out.Contents())
			Eventually(func() string { return get(r.base + "/") }, 10*time.Second).Should(
				And(ContainSubstring(overlay), ContainSubstring("myhook.js")),
				"a plugin that fails to load shows in the overlay")

			// Saving the plugin runs a full rebuild, which loads it again.
			Eventually(func() string {
				write(root, "plugins/myhook.js", hookOK)
				return get(r.base + "/")
			}, 30*time.Second, 500*time.Millisecond).Should(
				And(ContainSubstring("HOOKED"), Not(ContainSubstring(overlay))),
				"once the plugin is fixed, it loads and the overlay clears:\n%s", r.out.Contents())
		})

		It("shows the error when an edit breaks a plugin, and recovers", func() {
			root := newSite()
			write(root, "plugins/myhook.js", hookOK)
			r := start("dev", root)
			Expect(r.base).NotTo(BeEmpty(), r.out.Contents())
			Eventually(func() string { return get(r.base + "/") }, 10*time.Second).Should(ContainSubstring("HOOKED"))

			Eventually(func() string {
				write(root, "plugins/myhook.js", hookBroken)
				return get(r.base + "/")
			}, 30*time.Second, 500*time.Millisecond).Should(
				And(ContainSubstring(overlay), ContainSubstring("myhook.js")),
				"a plugin an edit breaks shows in the overlay:\n%s", r.out.Contents())

			Eventually(func() string {
				write(root, "plugins/myhook.js", hookOK)
				return get(r.base + "/")
			}, 30*time.Second, 500*time.Millisecond).Should(
				And(ContainSubstring("HOOKED"), Not(ContainSubstring(overlay))),
				"once the plugin is fixed, it loads and the overlay clears:\n%s", r.out.Contents())
		})
	})
})
