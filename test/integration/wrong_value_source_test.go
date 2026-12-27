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

// ── A build error never names the wrong file for a value (issue #1720) ───
// A failed build says where the values on the failing line came from. When
// the template or a partial gives page another meaning, page.n isn't the
// page's front matter, so the error must not name it.
//
// See PLAN.md → "Where a failing value came from (issue #1543)".

var _ = Describe("A build error never names the wrong file for a value (issue #1720)", func() {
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

	// failing divides by a value that's 0 or empty where it runs. The page's
	// own n is 7, which can't fail.
	const failing = "{{ 10 | divided_by: page.n }}"

	// failed builds the site, expects the build to fail, and returns the
	// terminal output and the sources that .alloy/build-errors.json names.
	failed := func(layout string) (string, []valueSource) {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write("layouts/default.liquid", layout)
		write("data/other.yaml", "n: 0\n")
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
		return string(out), report.Errors[0].Values
	}

	const post = "---\ntitle: Post\nn: 7\nlist: [{n: 0}]\n---\nPost\n"

	DescribeTable("names no file when page isn't the page",
		func(layout, partial string) {
			write("content/post.md", post)
			if partial != "" {
				write("layouts/"+partial, failing)
			}
			out, values := failed(layout)
			Expect(values).To(BeEmpty(), "page.n on this line isn't the one in the front matter")
			Expect(out).NotTo(ContainSubstring("page.n came from"))
			Expect(out).To(ContainSubstring("couldn't trace"))
		},
		Entry("after increment", "{% increment page %}\n"+failing, ""),
		Entry("after decrement", "{% decrement page %}\n"+failing, ""),
		Entry("in a partial given page twice",
			"{% render 'card' with site.data.other as page, page: page %}", "card.liquid"),
		Entry("in a partial used by two names, with different values",
			"{% render 'card', page: page %}{% render './card', page: site.data.other %}", "card.liquid"),
		Entry("in a loop over page with an endfor in nested comments",
			"{% for page in page.list %}{% comment %}{% comment %}{% endcomment %}{% endfor %}{% endcomment %}\n"+failing+"{% endfor %}", ""),
		Entry("in an included partial whose name ends in page",
			"{% include 'cards/page' %}", "cards/page.liquid"),
	)

	It("names the front matter in a partial that gets the page itself", func() {
		write("content/post.md", "---\ntitle: Post\nn: 0\n---\nPost\n")
		write("layouts/cards/page.liquid", failing)
		out, values := failed("{% comment %}{% comment %}{% endcomment %}{% endcomment %}{% increment count %}{% render './cards/page', page: page %}")
		Expect(values).To(ConsistOf(valueSource{Name: "page.n", File: "content/post.md", Line: 3}))
		Expect(out).To(ContainSubstring("page.n came from content/post.md, line 3"))
	})

	It("names _data.yaml when a folder is called _data.yml", func() {
		write("content/blog/_data.yml/note.txt", "a folder, not a data file")
		write("content/blog/_data.yaml", "n: 0\n")
		write("content/blog/post.md", "---\ntitle: Post\n---\nPost\n")
		_, values := failed(failing)
		Expect(values).To(ConsistOf(valueSource{Name: "page.n", File: "content/blog/_data.yaml", Line: 1}))
	})

	It("names no file when Liquid works out a key in brackets", func() {
		// page.key is a text, so page.key.first is empty, and no group fits.
		write("content/post.md", "---\ntitle: Post\nkey: small\n---\nPost\n")
		write("data/groups.yaml", "small:\n  count: 5\n")
		out, values := failed("{{ 10 | divided_by: site.data.groups[page.key.first].count }}")
		Expect(values).To(BeEmpty(), "groups.small isn't what the template reads")
		Expect(out).NotTo(ContainSubstring("data/groups.yaml"))
	})

	It("names the hook a page's value comes from, not a later one for site.data", func() {
		write("content/post.md", "---\ntitle: Post\n---\nPost\n")
		write("plugins/site.js", `export default function (alloy) {
  alloy.hook("onAfterValidation", {}, (p) => ({ cascade: { ...p.cascade, other: { n: "none" } } }));
}
`)
		write("plugins/page.js", `export default function (alloy) {
  alloy.hook("onContentLoaded", { pages: true }, (pages) => pages.map((p) => ({
    ...p, frontMatter: { ...p.frontMatter, other: { n: "none" } },
  })));
}
`)
		_, values := failed("{{ 10 | divided_by: page.other.n }}")
		Expect(values).To(ConsistOf(valueSource{Name: "page.other.n", Plugin: "plugins/page.js", Hook: "onContentLoaded"}))
	})
})
