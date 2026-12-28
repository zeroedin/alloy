package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── An object in front matter wins over a data file (issue #1680) ───────
// The data cascade merges objects key by key, and the higher level wins:
// front matter, then each folder's _data.yaml, then the files in data/. An
// object at a higher level lost to anything but an object read from front
// matter or _data.yaml: to an object in a data file, a list and a string.
//
// See PLAN.md → "Merge Rules".

var _ = Describe("An object in front matter wins over a data file (issue #1680)", func() {
	var binary, root string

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
	built := func(rel string) string {
		GinkgoHelper()
		out, err := build()
		Expect(err).NotTo(HaveOccurred(), "the build failed:\n%s", out)
		b, err := os.ReadFile(filepath.Join(root, "_site", rel))
		Expect(err).NotTo(HaveOccurred())
		return string(b)
	}

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)

		root = GinkgoT().TempDir()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write("layouts/default.liquid",
			"name=[{{ page.author.name }}] role=[{{ page.author.role }}] "+
				"site=[{{ page.author.links.site }}] feed=[{{ page.author.links.feed }}] "+
				"data=[{{ site.data.author.name }}]")
		write("data/author.yaml", "name: Data\nrole: editor\nlinks:\n  site: data-site\n  feed: data-feed\n")
	})

	It("merges the object in front matter over the one in the data file", func() {
		write("content/index.md", "---\nauthor:\n  name: Ana\n  links:\n    site: ana-site\n---\n")
		Expect(built("index.html")).To(ContainSubstring(
			"name=[Ana] role=[editor] site=[ana-site] feed=[data-feed]"))
	})

	It("merges a folder's _data.yaml over the data file, and front matter over both", func() {
		write("content/blog/_data.yaml", "author:\n  name: Folder\n  role: writer\n")
		write("content/blog/plain.md", "---\ntitle: Plain\n---\n")
		write("content/blog/own.md", "---\nauthor:\n  name: Ana\n---\n")
		Expect(built("blog/plain/index.html")).To(ContainSubstring("name=[Folder] role=[writer] site=[data-site]"))
		Expect(built("blog/own/index.html")).To(ContainSubstring("name=[Ana] role=[writer] site=[data-site]"))
	})

	// Guard: the data file's object is shared by every page.
	It("leaves site.data and the other pages as they are", func() {
		write("content/index.md", "---\nauthor:\n  name: Ana\n---\n")
		write("content/other.md", "---\ntitle: Other\n---\n")
		Expect(built("index.html")).To(ContainSubstring("data=[Data]"))
		Expect(built("other/index.html")).To(ContainSubstring("name=[Data]"))
	})

	DescribeTable("replaces what isn't an object",
		func(rel, body string) {
			Expect(os.Remove(filepath.Join(root, "data/author.yaml"))).To(Succeed())
			write(rel, body)
			write("content/index.md", "---\nauthor:\n  name: Ana\n---\n")
			Expect(built("index.html")).To(ContainSubstring("name=[Ana]"))
		},
		Entry("a list in a data file", "data/author.yaml", "- Data\n- Other\n"),
		Entry("a string in a folder's _data.yaml", "content/_data.yaml", "author: Folder\n"),
	)

	It("names the file that each value of a merged object came from in a build error", func() {
		write("data/author.yaml", "name: Data\nposts: 0\nyears: 3\n")
		write("layouts/default.liquid", "{{ page.author.years | divided_by: page.author.posts }}")
		write("content/index.md", "---\nauthor:\n  years: 5\n---\n")
		out, err := build()
		Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
		Expect(out).To(ContainSubstring("page.author.years came from content/index.md, line 3"))
		Expect(out).To(ContainSubstring("page.author.posts came from data/author.yaml, line 2"))
	})

	DescribeTable("names the file of an object with nothing in it in a build error (issue #1770)",
		func(value, rel, body string) {
			write("data/author.yaml", "name: Data\n")
			write("content/index.md", "---\ntitle: Home\n---\n")
			write("layouts/default.liquid", "{{ 10 | divided_by: "+value+".size }}")
			write(rel, body)
			out, err := build()
			Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
			Expect(out).To(ContainSubstring(value+".size came from "+rel), "the output:\n%s", out)
		},
		Entry("in a data file", "page.author", "data/author.yaml", "{}\n"),
		Entry("inside another object", "page.author.links", "data/author.yaml", "name: Data\nlinks: {}\n"),
		Entry("in a folder's _data.yaml", "page.team", "content/_data.yaml", "team: {}\n"),
		Entry("in front matter", "page.team", "content/index.md", "---\nteam: {}\n---\n"),
	)
})
