package integration_test

import (
	"encoding/json"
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
	. "github.com/onsi/gomega/gstruct"
)

// ── Build errors keep their structure (issue #1542) ─────────────────────
// A failed build reports what's known about the failure, not only a
// flattened message:
//   - file: the file that failed, from the project root (a layout, a
//     content file, a data file or a plugin)
//   - line: the line in that file, where it's known
//   - page: the page being built, by its source file, where there is one
//   - markup: the failing line, as written
//   - stage: config, content, data, hook or render; hook also names the
//     hook
//
// The error's message is unchanged. alloy build prints it as before, then
// the file and line, the page and the markup on their own lines. alloy dev's
// overlay shows the same. After every build and every alloy dev rebuild,
// Alloy writes .alloy/build-errors.json, with an empty list when it passed.
// A build still stops at its first error.
//
// See PLAN.md → "Structured build errors (issue #1542)".

type buildError struct {
	Stage   string `json:"stage"`
	Hook    string `json:"hook"`
	Message string `json:"message"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Page    string `json:"page"`
	Markup  string `json:"markup"`
}

type buildErrors struct {
	Version int          `json:"version"`
	Errors  []buildError `json:"errors"`
}

var _ = Describe("Build errors keep their structure (issue #1542)", func() {
	const divide = "{{ 1 | divided_by: 0 }}"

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

	newSite := func() string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\nHome\n")
		return root
	}

	build := func(root string) (string, error) {
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	readErrors := func(root string) buildErrors {
		GinkgoHelper()
		b, err := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
		Expect(err).NotTo(HaveOccurred(), "every build writes .alloy/build-errors.json")
		var e buildErrors
		Expect(json.Unmarshal(b, &e)).To(Succeed())
		Expect(e.Version).To(Equal(1))
		Expect(e.Errors).NotTo(BeNil(), "the list is always there, [] when it's empty")
		return e
	}

	// failed builds root, expects it to fail, and returns the terminal
	// output and the one error in .alloy/build-errors.json.
	failed := func(root string) (string, buildError) {
		GinkgoHelper()
		out, err := build(root)
		Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
		e := readErrors(root)
		Expect(e.Errors).To(HaveLen(1), "a build stops at its first error")
		return out, e.Errors[0]
	}

	// An empty errors list means the build passed, so a config error, which
	// stops alloy build before anything is built, can't leave the last
	// build's list in place.
	Context("a config that fails", func() {
		It("replaces the last build's empty list when a config value is invalid", func() {
			root := newSite()
			out, err := build(root)
			Expect(err).NotTo(HaveOccurred(), out)
			Expect(readErrors(root).Errors).To(BeEmpty())

			write(root, "alloy.config.yaml", "title: X\n")
			out, e := failed(root)
			Expect(e.Stage).To(Equal("config"))
			Expect(e.File).To(Equal("alloy.config.yaml"))
			Expect(e.Message).To(ContainSubstring("baseURL"))
			Expect(out).To(ContainSubstring("Error: " + e.Message))
		})

		It("replaces it when the config file can't be parsed", func() {
			root := newSite()
			out, err := build(root)
			Expect(err).NotTo(HaveOccurred(), out)

			write(root, "alloy.config.yaml", "title: [X\nbaseURL: http://localhost\n")
			_, e := failed(root)
			Expect(e.Stage).To(Equal("config"))
			Expect(e.File).To(Equal("alloy.config.yaml"))
		})
	})

	Context("a layout that fails", func() {
		It("names the layout, the line, the page and the markup of a render error", func() {
			root := newSite()
			write(root, "layouts/default.liquid", "<html>\n<body>\n"+divide+"\n{{ content }}\n</body></html>\n")
			out, e := failed(root)

			Expect(e).To(MatchFields(IgnoreExtras, Fields{
				"Stage":  Equal("render"),
				"File":   Equal("layouts/default.liquid"),
				"Line":   Equal(3),
				"Page":   Equal("content/index.md"),
				"Markup": Equal(divide),
			}))
			Expect(e.Message).To(ContainSubstring("divided by 0"))

			Expect(out).To(ContainSubstring("Error: "+e.Message), "the message is unchanged")
			Expect(out).To(MatchRegexp(`(?m)^\s+file:\s+layouts/default\.liquid:3$`))
			Expect(out).To(MatchRegexp(`(?m)^\s+page:\s+content/index\.md$`))
			Expect(out).To(MatchRegexp(`(?m)^\s+markup:\s+` + regexp.QuoteMeta(divide) + `$`))
		})

		It("names the layout, the line, the page and the markup of a syntax error", func() {
			root := newSite()
			write(root, "layouts/default.liquid", "<html>\n<body>\n{% unknowntag %}\n{{ content }}\n</body></html>\n")
			_, e := failed(root)

			Expect(e).To(MatchFields(IgnoreExtras, Fields{
				"File":   Equal("layouts/default.liquid"),
				"Line":   Equal(3),
				"Page":   Equal("content/index.md"),
				"Markup": Equal("{% unknowntag %}"),
			}))
			Expect(e.Message).To(ContainSubstring("Unknown tag 'unknowntag'"))
		})
	})

	It("counts a content file's line from the top of the file", func() {
		root := newSite()
		write(root, "content/index.md", "---\ntitle: Home\nlayout: default\n---\nLine one\n\n"+divide+"\n")
		_, e := failed(root)

		Expect(e).To(MatchFields(IgnoreExtras, Fields{
			"File":   Equal("content/index.md"),
			"Line":   Equal(7),
			"Page":   Equal("content/index.md"),
			"Markup": Equal(divide),
		}))
	})

	It("names the file and line of bad front matter", func() {
		root := newSite()
		write(root, "content/index.md", "---\ntitle: Home\nlayout: default\nextra: a: b\n---\nHome\n")
		_, e := failed(root)

		Expect(e).To(MatchFields(IgnoreExtras, Fields{
			"Stage":  Equal("content"),
			"File":   Equal("content/index.md"),
			"Line":   Equal(4),
			"Markup": Equal("extra: a: b"),
		}))
	})

	It("names the file and line of a bad data file", func() {
		root := newSite()
		write(root, "data/bad.yaml", "a: 1\nb: c: d\n")
		_, e := failed(root)

		Expect(e).To(MatchFields(IgnoreExtras, Fields{
			"Stage":  Equal("data"),
			"File":   Equal("data/bad.yaml"),
			"Line":   Equal(2),
			"Page":   BeEmpty(),
			"Markup": Equal("b: c: d"),
		}))
	})

	It("names the plugin and the hook that failed", func() {
		root := newSite()
		write(root, "plugins/bad.js", "export default function(alloy) {\n  alloy.hook('onPagesReady', { pages: true }, function(p) {\n    throw new Error('boom');\n  });\n}\n")
		_, e := failed(root)

		Expect(e).To(MatchFields(IgnoreExtras, Fields{
			"Stage": Equal("hook"),
			"Hook":  Equal("onPagesReady"),
			"File":  Equal("plugins/bad.js"),
		}))
		Expect(e.Message).To(ContainSubstring("boom"))
	})

	It("writes an empty list when the build passes", func() {
		root := newSite()
		out, err := build(root)
		Expect(err).NotTo(HaveOccurred(), out)

		Expect(readErrors(root).Errors).To(BeEmpty())
	})

	Context("in alloy dev", func() {
		It("shows the file, line, page and markup in the overlay, and keeps the file current", func() {
			root := newSite()
			write(root, "layouts/default.liquid", "<html>\n<body>\n"+divide+"\n{{ content }}\n</body></html>\n")
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			Expect(err).NotTo(HaveOccurred())
			port := ln.Addr().(*net.TCPAddr).Port
			ln.Close()
			out := gbytes.NewBuffer()
			cmd := exec.Command(binary, "dev", "--port", fmt.Sprint(port))
			cmd.Dir = root
			session, err := gexec.Start(cmd, out, out)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(func() {
				session.Interrupt()
				Eventually(session, 10*time.Second).Should(gexec.Exit())
			})
			Eventually(out, 30*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))

			// alloy dev takes the next port when this one is in use by now.
			served := regexp.MustCompile(`Serving at (http://localhost:\d+)`).FindSubmatch(out.Contents())
			resp, err := http.Get(string(served[1]) + "/")
			Expect(err).NotTo(HaveOccurred())
			body, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			Expect(err).NotTo(HaveOccurred())
			overlay := string(body)
			Expect(overlay).To(ContainSubstring("alloy-error-overlay"))
			Expect(overlay).To(ContainSubstring("layouts/default.liquid"))
			Expect(overlay).To(ContainSubstring("content/index.md"), "the overlay names the page being rendered")
			Expect(overlay).To(ContainSubstring(divide), "the overlay shows the failing markup")
			Expect(readErrors(root).Errors).To(HaveLen(1))

			// "Serving at" prints before the watcher has registered its
			// folders, so a write right after it can be missed.
			Eventually(func() int {
				write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
				b, err := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
				if err != nil {
					return -1
				}
				var e buildErrors
				if json.Unmarshal(b, &e) != nil || e.Version != 1 || e.Errors == nil {
					return -1
				}
				return len(e.Errors)
			}, 15*time.Second, 250*time.Millisecond).Should(Equal(0), "a rebuild that passes empties the list")
			Expect(strings.Contains(string(out.Contents()), "panic")).To(BeFalse())
		})
	})
})
