package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── A permalink to another site (issue #1672) ───────────────────────────
// permalink: https://x.example/a/ wrote the page to _site/https:/x.example/a/
// and put http://localhosthttps://x.example/a/ in the sitemap. A page is part
// of this site, so its permalink has to be a path. Anything else now stops
// the build.
//
// See PLAN.md → "A permalink is a path (issue #1672)".

var _ = Describe("A permalink to another site (issue #1672)", func() {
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

	build := func() (string, error) {
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	const page = "---\ntitle: A\nlayout: default\n"

	site := func(config string) {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n"+config)
		write("layouts/default.liquid", "[{{ page.url }}]")
		write("data/links.yaml", "- rest: /x.example/a/\n")
	}

	DescribeTable("stops the build, and names the page and the permalink", func(config, file, permalink, shown string) {
		site(config)
		write(file, page+permalink+"---\nx\n")

		out, err := build()
		Expect(err).To(HaveOccurred())
		Expect(out).To(And(ContainSubstring(file), ContainSubstring(shown), ContainSubstring("must be a path")))
		Expect(filepath.Join(root, "_site/https:")).NotTo(BeADirectory())
		Expect(filepath.Join(root, "_site/x.example")).NotTo(BeADirectory())
	},
		Entry("a full URL", "", "content/a.md", "permalink: https://x.example/a/\n", "https://x.example/a/"),
		Entry("a URL without its scheme", "", "content/a.md", "permalink: //x.example/a/\n", "//x.example/a/"),
		Entry("a template", "", "content/a.md",
			"permalink: \"{{ page.link }}\"\nlink: https://x.example/a/\n", "https://x.example/a/"),
		Entry("a template for each item", "", "content/a.md",
			"pagination:\n  data: site.data.links\n  perPage: 1\n  as: item\npermalink: \"/{{ item.rest }}\"\n",
			"//x.example/a/"),
		Entry("a site with languages", "languages: {en: {}, fr: {}}\n", "content/fr/a.md",
			"permalink: https://x.example/a/\n", "https://x.example/a/"),
	)

	It("stops the build for one from _data.yaml", func() {
		site("")
		write("content/blog/_data.yaml", "permalink: \"https://x.example/:slug/\"\n")
		write("content/blog/a.md", page+"---\nx\n")

		out, err := build()
		Expect(err).To(HaveOccurred())
		Expect(out).To(And(ContainSubstring("content/blog/a.md"), ContainSubstring("https://x.example/a/")))
	})

	// Guard: a path stays a path.
	It("still builds a path with a URL in it", func() {
		site("")
		write("content/a.md", page+"permalink: /links/https/\n---\nx\n")
		out, err := build()
		Expect(err).NotTo(HaveOccurred(), out)
		Expect(filepath.Join(root, "_site/links/https/index.html")).To(BeAnExistingFile())
	})
})
