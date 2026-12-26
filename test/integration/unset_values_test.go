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

// ── Build errors say when a value isn't set (issue #1686) ───────────────
// The error for a failing template line names where each value on it came
// from (issue #1543). A value that isn't set anywhere, such as a field with a
// typo in its name, was left out, so the error pointed only at the others.
// Now it's listed too: "page.perMinute isn't set", and in
// .alloy/build-errors.json {"name": "page.perMinute", "unset": true}.
//
// See PLAN.md → "Where a failing value came from (issue #1543)".

var _ = Describe("Build errors say when a value isn't set (issue #1686)", func() {
	type value struct {
		Name  string `json:"name"`
		File  string `json:"file"`
		Line  int    `json:"line"`
		Unset bool   `json:"unset"`
	}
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

	// failed builds a site with failing in its layout and one post with the
	// given front matter, and returns the terminal output and the values in
	// .alloy/build-errors.json.
	failed := func(failing, frontMatter string) (string, []value) {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\n")
		write("layouts/default.liquid", failing+"\n")
		write("content/post.md", "---\ntitle: Post\n"+frontMatter+"---\nPost\n")
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
		b, err := os.ReadFile(filepath.Join(root, ".alloy", "build-errors.json"))
		Expect(err).NotTo(HaveOccurred())
		var report struct {
			Errors []struct {
				Values []value `json:"values"`
			} `json:"errors"`
		}
		Expect(json.Unmarshal(b, &report)).To(Succeed())
		Expect(report.Errors).To(HaveLen(1))
		return string(out), report.Errors[0].Values
	}

	It("lists a page field that isn't set next to one that is", func() {
		out, values := failed("{{ page.words | divided_by: page.perMinute }}", "words: 900\n")
		Expect(values).To(Equal([]value{
			{Name: "page.words", File: "content/post.md", Line: 3},
			{Name: "page.perMinute", Unset: true},
		}))
		Expect(out).To(ContainSubstring("page.words came from content/post.md, line 3\n  page.perMinute isn't set\n"))
	})

	It("lists a missing key in a data file, and no line about tracing", func() {
		write("data/settings.yaml", "count: 3\n")
		out, values := failed("{{ 10 | divided_by: site.data.settings.cuont }}", "")
		Expect(values).To(Equal([]value{{Name: "site.data.settings.cuont", Unset: true}}))
		Expect(out).To(ContainSubstring("site.data.settings.cuont isn't set"))
		Expect(out).NotTo(ContainSubstring("couldn't trace"))
	})

	It("lists a missing field of a pagination variable", func() {
		write("data/team.yaml", "- name: ann\n")
		out, values := failed("{{ 10 | divided_by: member.count }}",
			"pagination:\n  data: site.data.team\n  perPage: 1\n  as: member\n")
		Expect(values).To(Equal([]value{{Name: "member.count", Unset: true}}))
		Expect(out).To(ContainSubstring("member.count isn't set"))
	})

	// Guard: a field without a value is in a file, and that's the one to fix.
	It("names the file of a field that's there but empty", func() {
		out, values := failed("{{ 10 | divided_by: page.count }}", "count:\n")
		Expect(values).To(Equal([]value{{Name: "page.count", File: "content/post.md", Line: 3}}))
		Expect(out).NotTo(ContainSubstring("isn't set"))
	})
})
