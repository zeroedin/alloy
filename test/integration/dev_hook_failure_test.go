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

// ── alloy dev re-renders everything after a full rebuild's content hook
// times out (issue #1457) ───────────────────────────────────────────────────
// A full rebuild in alloy dev fails on a content hook's error, and the next
// rebuild is full again (issue #1316). A timeout is only a warning, so the
// full rebuild succeeds and writes every page without that hook's fields.
// The next rebuild must then re-render every page, as after an incremental
// rebuild whose hook failed (internal/pipeline/hook_failure_rebuild_test.go).
// Before, later rebuilds re-rendered only what changed, so the rest kept
// the output without the fields.
//
// This drives the real binary: only the alloy dev command runs a full
// rebuild between incremental ones. A change to a plugin file makes it run
// one.
//
// See PLAN.md → "After a content hook fails, the next rebuild re-renders
// everything (issue #1457)".
var _ = Describe("alloy dev after a full rebuild whose content hook timed out (issue #1457)", func() {
	// hookJS sets every page's excerpt to "E", or sleeps past the 300ms
	// limit when mode.txt says "timeout".
	const hookJS = `import fs from 'node:fs';
export const runtime = "node";
export default function(alloy) {
  alloy.hook('onContentLoaded', { pages: true }, async (pages) => {
    let mode = 'ok';
    try { mode = fs.readFileSync('mode.txt', 'utf8').trim(); } catch (e) {}
    if (mode === 'timeout') await new Promise(r => setTimeout(r, 1500));
    return pages.map(p => ({ ...p, frontMatter: { ...p.frontMatter, excerpt: 'E' } }));
  });
}
`

	write := func(root, rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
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

	It("re-renders every page on the next rebuild", func() {
		if _, err := exec.LookPath("node"); err != nil {
			Skip("node is not installed")
		}
		binary, err := gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)

		root := GinkgoT().TempDir()
		post := func(title string) string {
			return "---\ntitle: " + title + "\ndate: 2026-01-01\ntags: [\"a\"]\nlayout: post\n---\n" + strings.ToLower(title)
		}
		list := "{% if p.layout == 'post' %}[{{ p.title }}={{ p.excerpt }}]{% endif %}"
		write(root, "alloy.config.yaml", "title: X\nbaseURL: http://localhost\nplugins:\n  timeout: 300\ntaxonomies:\n  tags: {}\n")
		write(root, "layouts/default.liquid", "{{ content }}")
		write(root, "layouts/post.liquid", "{{ content }}")
		write(root, "layouts/solo.liquid", "SOLO1:{{ content }}")
		write(root, "layouts/home.liquid", "LIST:{% for p in site.pages %}"+list+"{% endfor %}")
		write(root, "layouts/taxonomies/tags.liquid", "TAG:{% for p in taxonomy.pages %}"+list+"{% endfor %}")
		write(root, "content/index.md", "---\ntitle: Home\nlayout: home\n---\nhome")
		write(root, "content/solo.md", "---\ntitle: Solo\nlayout: solo\n---\nsolo")
		write(root, "content/blog/one.md", post("One"))
		write(root, "content/blog/two.md", post("Two"))
		write(root, "static/site.css", "body{}")
		write(root, "plugins/excerpt.js", hookJS)
		write(root, "mode.txt", "ok")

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
		base := "http://localhost:" + string(regexp.MustCompile(`Serving at http://localhost:(\d+)`).FindSubmatch(out.Contents())[1])
		Expect(get(base+"/")).To(ContainSubstring("[One=E]"), "sanity: the hook ran on the startup build")

		// The watcher starts after "Serving at": rewrite a page with its own
		// content until it reports a rebuild. Unchanged content isn't a body
		// edit, so that rebuild re-renders only solo.md.
		Eventually(func() bool {
			write(root, "content/solo.md", "---\ntitle: Solo\nlayout: solo\n---\nsolo")
			return strings.Contains(string(out.Contents()), "rebuild complete")
		}, 15*time.Second, 250*time.Millisecond).Should(BeTrue())
		out.Clear()

		// A full rebuild whose hook times out: every page loses the excerpt.
		// mode.txt is in the project root, which alloy dev doesn't watch.
		write(root, "mode.txt", "timeout")
		write(root, "plugins/excerpt.js", hookJS+"// rebuilt\n")
		Eventually(out, 30*time.Second).Should(gbytes.Say(`rebuild complete\n`))
		Expect(get(base+"/")).To(ContainSubstring("[One=]"), "sanity: the timed-out hook's excerpt is gone")

		// The hook works again; edit a layout only solo.md uses. Read the
		// pages once alloy dev reports that rebuild done: the solo page can
		// be written before the others.
		write(root, "mode.txt", "ok")
		write(root, "layouts/solo.liquid", "SOLO2:{{ content }}")
		Eventually(out, 15*time.Second).Should(gbytes.Say(`rebuild complete \(incremental\)`))
		Expect(get(base+"/solo/")).To(ContainSubstring("SOLO2:"), "sanity: the layout edit was rebuilt")
		Expect(get(base+"/")).To(ContainSubstring("[One=E]"),
			"the rebuild after a full rebuild whose hook timed out must re-render every page")
		Expect(get(base + "/tags/a/")).To(ContainSubstring("[One=E]"))
	})
})
