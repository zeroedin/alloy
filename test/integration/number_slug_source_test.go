package integration_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── A build error names the plugin that set a slug to a number (#1736) ────
// Alloy turns a slug that is a number into text, and compared that text with
// the number that a hook returned. They're never the same, so the error said
// that it couldn't trace the value.
//
// See PLAN.md → "Where a failing value came from (issue #1543)".

var _ = Describe("A build error names the source of a slug that is a number (issue #1736)", func() {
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

	DescribeTable("names it",
		func(frontMatter string, files map[string]string, want valueSource) {
			write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
			write("layouts/default.liquid", "{{ page.slug | size | divided_by: 0 }}")
			write("content/post.md", "---\ntitle: Post\n"+frontMatter+"---\nPost\n")
			for rel, body := range files {
				write(rel, body)
			}
			cmd := exec.Command(binary, "build")
			cmd.Dir = root
			out, err := cmd.CombinedOutput()
			Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
			Expect(string(out)).To(ContainSubstring("divided by 0"))

			b, err := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
			Expect(err).NotTo(HaveOccurred())
			var report struct {
				Errors []tracedError `json:"errors"`
			}
			Expect(json.Unmarshal(b, &report)).To(Succeed())
			Expect(report.Errors).To(HaveLen(1))
			want.Name = "page.slug"
			Expect(report.Errors[0].Values).To(ConsistOf(want))
		},
		Entry("from the page's front matter", "slug: 123\n", nil,
			valueSource{File: "content/post.md", Line: 3}),
		Entry("from onContentLoaded", "", map[string]string{"plugins/slug.js": `export default function (alloy) {
  alloy.hook("onContentLoaded", { pages: true }, (pages) => pages.map((p) => ({
    ...p, frontMatter: { ...p.frontMatter, slug: 123 },
  })));
}
`}, valueSource{Plugin: "plugins/slug.js", Hook: "onContentLoaded"}),
		Entry("from onDataCascadeReady", "slug: 7\n", map[string]string{"plugins/slug.js": `export default function (alloy) {
  alloy.hook("onDataCascadeReady", { pages: true }, (pages) => pages.map((p) => ({
    ...p, data: { ...p.data, slug: 123 },
  })));
}
`}, valueSource{Plugin: "plugins/slug.js", Hook: "onDataCascadeReady"}),
	)
})
