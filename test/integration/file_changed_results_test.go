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

// ── alloy dev honors what a JS plugin's onFileChanged returns (issue #1500) ──
// A plugin that renders from a passthrough file declares it with
// addDependencies, and its onFileChanged hook names the file when it
// changes (invalidateByDependency). A passthrough change is otherwise only
// copied, so naming it is what makes alloy dev rebuild the pages that
// depend on it (issue #1100). A JS plugin's hook result arrives as an
// *ordered.Map, which the parser ignored, so the page kept its old output.
//
// This drives the real binary: the rebuild decision lives in the alloy dev
// command's watcher loop.
//
// See PLAN.md → "Plugin Dependency Tracking — Targeted Incremental Rebuilds
// (issue #1100)".
var _ = Describe("alloy dev and a JS plugin's onFileChanged result (issue #1500)", func() {
	var binary string

	BeforeEach(func() {
		if _, err := exec.LookPath("node"); err != nil {
			Skip("node is not installed")
		}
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

	// The page hook appends the text of elements/tag.txt and declares that
	// file as the page's dependency; onFileChanged names any changed file in
	// elements/.
	const tagPlugin = `import fs from "node:fs";
export const runtime = "node";
export default function (alloy) {
  alloy.hook("onPageRendered", {}, (page) => ({
    html: page.html + "TAG:" + fs.readFileSync("elements/tag.txt", "utf8").trim(),
    addDependencies: ["elements/tag.txt"],
  }));
  alloy.hook("onFileChanged", {}, (events) => {
    const changed = events.filter((ev) => ev.Path.startsWith("elements/")).map((ev) => ev.Path);
    if (changed.length > 0) return { invalidateByDependency: changed };
  });
}
`

	It("rebuilds a page whose dependency the hook names", func() {
		root := GinkgoT().TempDir()
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\npassthrough:\n  - from: \"elements\"\n")
		write(root, "layouts/default.liquid", "<html><body>{{ content }}</body></html>")
		write(root, "content/index.md", "---\ntitle: Home\n---\nhome\n")
		write(root, "content/other.md", "---\ntitle: Other\n---\nother\n")
		write(root, "package.json", `{"type": "module"}`)
		write(root, "elements/tag.txt", "one")
		write(root, "plugins/tag.js", tagPlugin)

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
		base := "http://localhost:" + string(regexp.MustCompile(`Serving at http://localhost:(\d+)`).FindSubmatch(out.Contents())[1])
		Eventually(func() string { return get(base + "/") }, 10*time.Second).Should(ContainSubstring("TAG:one"),
			"sanity: the page hook renders the tag")

		// The watcher registers its folders after "Serving at": wait until it
		// reports a change before the change under test.
		Eventually(func() bool {
			write(root, "content/other.md", "---\ntitle: Other\n---\nother\n")
			return strings.Contains(string(out.Contents()), "rebuilding")
		}, 15*time.Second, 250*time.Millisecond).Should(BeTrue(), "sanity: the watcher reports a change")
		// That warm-up rebuild re-renders the home page, which reads
		// elements/tag.txt again, so wait until every rebuild has finished
		// before changing it.
		count := func(s string) int { return strings.Count(string(out.Contents()), s) }
		var last string
		var since time.Time
		Eventually(func() bool {
			started, ended := count("rebuilding"), count("rebuild complete")+count("rebuild failed")
			if key := fmt.Sprint(started, "/", ended); key != last {
				last, since = key, time.Now()
			}
			return started == ended && time.Since(since) >= time.Second
		}, 30*time.Second, 100*time.Millisecond).Should(BeTrue(),
			"sanity: the warm-up rebuilds finish, and none starts for a second")

		write(root, "elements/tag.txt", "two")
		Eventually(func() string { return get(base + "/") }, 30*time.Second, 200*time.Millisecond).Should(
			ContainSubstring("TAG:two"),
			"the page that depends on elements/tag.txt must be rebuilt when onFileChanged names it:\n%s", out.Contents())
	})
})
