package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── Tags whose slugs start the same way (issue #1623) ──────────────────
// /tags/java/ and /tags/javascript/ are different pages, so a site can have
// both tags. The build used to stop with "duplicate term slugs: [java]",
// because it also counted a slug that's the start of another one. Only terms
// with the same slug, such as C++ and C, claim the same page.
//
// See PLAN.md → "Terms with the same slug (issue #1623)".

var _ = Describe("Tags whose slugs start the same way (issue #1623)", func() {
	var binary string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
	})

	// build builds a site with one post for each tag.
	build := func(tags ...string) (root, out string, err error) {
		GinkgoHelper()
		root = GinkgoT().TempDir()
		write := func(rel, body string) {
			path := filepath.Join(root, rel)
			Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
			Expect(os.WriteFile(path, []byte(body), 0644)).To(Succeed())
		}
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\ntaxonomies:\n  tags: {}\n")
		write("layouts/default.liquid", "{{ content }}")
		write("layouts/tags.liquid", "<h1>{{ taxonomy.term }}</h1>{% for p in taxonomy.pages %}{{ p.title }};{% endfor %}")
		for i, tag := range tags {
			name := string(rune('a' + i))
			write("content/"+name+".md", "---\ntitle: Post "+name+"\nlayout: default\ntags: [\""+tag+"\"]\n---\nx\n")
		}
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		b, err := cmd.CombinedOutput()
		return root, string(b), err
	}

	DescribeTable("builds a page for each tag", func(shorter, shorterSlug, longer, longerSlug string) {
		root, out, err := build(shorter, longer)
		Expect(err).NotTo(HaveOccurred(), out)

		page := func(slug string) string {
			b, err := os.ReadFile(filepath.Join(root, "_site", "tags", slug, "index.html"))
			Expect(err).NotTo(HaveOccurred())
			return string(b)
		}
		Expect(page(shorterSlug)).To(And(ContainSubstring("Post a;"), Not(ContainSubstring("Post b;"))))
		Expect(page(longerSlug)).To(And(ContainSubstring("Post b;"), Not(ContainSubstring("Post a;"))))
	},
		Entry("java and javascript", "java", "java", "javascript", "javascript"),
		Entry("go and golang", "go", "go", "golang", "golang"),
		Entry("CSS and CSS Grid", "CSS", "css", "CSS Grid", "css-grid"),
	)

	// Guard: two tags that claim the same page still stop the build.
	It("still stops the build when two tags have the same slug", func() {
		_, out, err := build("C++", "C")
		Expect(err).To(HaveOccurred(), "both build to /tags/c/")
		Expect(out).To(And(ContainSubstring("tags/C++"), ContainSubstring("tags/c/index.html")))
	})
})
