package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── outputs and aliases on a paginated page (issue #1669) ───────────────
// The pages that pagination makes didn't get their source's outputs and
// aliases, so there was no JSON file and no redirect, and no warning.
//
// See PLAN.md → "Outputs and aliases (issue #1669)".

var _ = Describe("outputs and aliases on a paginated page (issue #1669)", func() {
	var binary, root string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
		root = GinkgoT().TempDir()
	})

	write := func(rel, body string) {
		GinkgoHelper()
		path := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
	}

	// build builds a list page over three items, two to a page, with extra
	// front matter, and returns a function that reads a file of the output.
	build := func(extra string) func(string) string {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write("layouts/default.liquid", "html {{ page.url }}")
		write("layouts/default.json.liquid", `{"url": "{{ page.url }}", "page": {{ pagination.pageNumber }}}`)
		write("data/team.yaml", "- slug: a\n- slug: b\n- slug: c\n")
		write("content/list.md", "---\ntitle: List\nlayout: default\n"+extra+"---\nx\n")
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
		return func(rel string) string {
			b, _ := os.ReadFile(filepath.Join(root, "_site", rel))
			return string(b)
		}
	}
	const (
		byTwo  = "pagination:\n  data: site.data.team\n  perPage: 2\n  as: members\n"
		byItem = "pagination:\n  data: site.data.team\n  perPage: 1\n  as: member\npermalink: \"/team/{{ member.slug }}/\"\n"
	)

	It("writes every page in every format", func() {
		file := build(byTwo + "outputs: [html, json]\n")
		Expect(file("list/index.html")).To(Equal("html /list/"))
		Expect(file("list/index.json")).To(MatchJSON(`{"url": "/list/", "page": 1}`))
		Expect(file("list/page/2/index.html")).To(Equal("html /list/page/2/"))
		Expect(file("list/page/2/index.json")).To(MatchJSON(`{"url": "/list/page/2/", "page": 2}`))
	})

	It("writes every page made per item in every format", func() {
		file := build(byItem + "outputs: [html, json]\n")
		Expect(file("team/a/index.json")).To(MatchJSON(`{"url": "/team/a/", "page": 1}`))
		Expect(file("team/c/index.json")).To(MatchJSON(`{"url": "/team/c/", "page": 3}`))
	})

	It("sends an alias to the first page", func() {
		file := build(byTwo + "aliases: [/old-list/]\n")
		Expect(file("old-list/index.html")).To(ContainSubstring("/list/"))
		Expect(file("old-list/index.html")).NotTo(ContainSubstring("/list/page/2/"))
	})
})
