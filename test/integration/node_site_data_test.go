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
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

// ── A Node plugin reads site data as alloy.data (issue #1509) ─────────────
// A plugin without Node reads the site's data as alloy.data, the data
// templates read as site.data. In a Node plugin alloy.data was undefined,
// so its filters and hooks had no way to read a data file.
//
// These drive the real binary: a build runs a Node plugin's page hook on a
// pool of Node processes, and alloy dev sets the data again when a data file
// changes.
//
// See PLAN.md → "A Node plugin reads site data as alloy.data (issue #1509)".
var _ = Describe("A Node plugin and alloy.data (issue #1509)", func() {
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

	// The Node plugin reads data/nav.yaml in a filter and in its page hook.
	// The hook also reads a key that another plugin's onDataFetched adds.
	const nodePlugin = `export const runtime = "node";
export default function (alloy) {
  alloy.filter("navtitle", (s) => s + "/" + alloy.data.nav.title);
  alloy.hook("onPageRendered", {}, (page) => ({
    html: page.html + " H:" + alloy.data.nav.title + "/" + alloy.data.added,
  }));
}
`
	const dataPlugin = `export default function (alloy) {
  alloy.hook("onDataFetched", {}, (data) => { data.added = "by-hook"; return data; });
}
`
	const pages = 12

	newSite := func() string {
		GinkgoHelper()
		root := GinkgoT().TempDir()
		// Four workers, so the page hook runs on a pool whatever the machine.
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\nplugins:\n  workers: 4\n")
		write(root, "package.json", `{"type": "module"}`)
		write(root, "data/nav.yaml", "title: Main\n")
		write(root, "layouts/default.liquid", `<html><body>{{ content }} F:{{ page.title | navtitle }}</body></html>`)
		write(root, "content/index.md", "---\ntitle: Home\n---\nhome\n")
		for i := 1; i < pages; i++ {
			write(root, fmt.Sprintf("content/p%d.md", i), fmt.Sprintf("---\ntitle: P%d\n---\npage %d\n", i, i))
		}
		write(root, "plugins/site-data.js", nodePlugin)
		write(root, "plugins/add-data.js", dataPlugin)
		return root
	}

	It("gives a filter and a page hook the site data, on every page of a build", func() {
		root := newSite()
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Expect(err).NotTo(HaveOccurred())
		Eventually(session, 120*time.Second).Should(gexec.Exit())
		out := string(session.Out.Contents()) + string(session.Err.Contents())
		Expect(session.ExitCode()).To(Equal(0), out)

		read := func(rel string) string {
			GinkgoHelper()
			b, err := os.ReadFile(filepath.Join(root, "_site", rel))
			Expect(err).NotTo(HaveOccurred())
			return string(b)
		}
		home := read("index.html")
		Expect(home).To(ContainSubstring("F:Home/Main"), "the filter reads data/nav.yaml")
		Expect(home).To(ContainSubstring("H:Main/by-hook"),
			"the page hook reads data/nav.yaml and the key onDataFetched added")
		for i := 1; i < pages; i++ {
			page := read(fmt.Sprintf("p%d/index.html", i))
			Expect(page).To(ContainSubstring(fmt.Sprintf("F:P%d/Main", i)), "page %d", i)
			Expect(page).To(ContainSubstring("H:Main/by-hook"), "page %d: every Node process has the data", i)
		}
	})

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

	It("gives the new data in alloy dev after a data file changes", func() {
		root := newSite()
		out := gbytes.NewBuffer()
		cmd := exec.Command(binary, "dev", "--port", fmt.Sprint(freePort()))
		cmd.Dir = root
		session, err := gexec.Start(cmd, out, out)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			session.Interrupt()
			Eventually(session, 10*time.Second).Should(gexec.Exit())
		})
		Eventually(out, 60*time.Second).Should(gbytes.Say(`Serving at http://localhost:\d+`))
		base := "http://localhost:" + string(regexp.MustCompile(`Serving at http://localhost:(\d+)`).FindSubmatch(out.Contents())[1])
		Eventually(func() string { return get(base + "/") }, 10*time.Second).Should(
			And(ContainSubstring("F:Home/Main"), ContainSubstring("H:Main/by-hook")),
			"sanity: the plugin reads the data at startup:\n%s", out.Contents())

		// Change the data file, then keep editing the page until it is
		// rendered again with the new data: a data file change alone doesn't
		// re-render a page (issue #1288), and the watcher registers its
		// folders after "Serving at".
		n := 0
		Eventually(func() string {
			n++
			write(root, "data/nav.yaml", "title: Edited\n")
			write(root, "content/index.md", fmt.Sprintf("---\ntitle: Home\n---\nhome %d\n", n))
			return get(base + "/")
		}, 60*time.Second, time.Second).Should(
			And(ContainSubstring("F:Home/Edited"), ContainSubstring("H:Edited/by-hook")),
			"after data/nav.yaml changes, the plugin must read the new data:\n%s", out.Contents())
	})
})
