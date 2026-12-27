package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── A passthrough entry that copies the site into itself (issue #1690) ──
// An entry without from, such as one with a typo in the key, copied the whole
// project into the output folder. That's inside the project, so the copy went
// on copying itself until the path was too long.
//
// See PLAN.md → "Write containment (issue #1254)".

var _ = Describe("A passthrough entry that copies the site into itself (issue #1690)", func() {
	var binary, root string

	BeforeEach(func() {
		var err error
		binary, err = gexec.Build("github.com/zeroedin/alloy")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(gexec.CleanupBuildArtifacts)
		// ".." is then a folder of its own, not the system's temporary one.
		root = filepath.Join(GinkgoT().TempDir(), "site")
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

	site := func(passthrough string) {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: https://example.com\npassthrough:\n"+passthrough)
		write("layouts/default.liquid", "{{ content }}")
		write("content/index.md", "---\ntitle: Home\n---\nHome\n")
		write("vendor/lib.js", "lib")
	}

	DescribeTable("fails before it writes anything",
		func(passthrough, message string) {
			site(passthrough)
			out, err := build()
			Expect(err).To(HaveOccurred(), "the build must fail:\n%s", out)
			Expect(out).To(ContainSubstring("validation error: " + message))
			Expect(filepath.Join(root, "_site")).NotTo(BeAnExistingFile())
		},
		Entry("without from", "  - from: vendor\n    to: lib\n  - to: other\n",
			"passthrough[1].from: missing"),
		Entry("with the project as from", "  - from: \".\"\n    to: other\n",
			`passthrough[0].from: "." contains the output directory`),
		Entry("with a folder above the project as from", "  - from: \"..\"\n    to: other\n",
			`passthrough[0].from: ".." contains the output directory`),
	)

	// Guard: this works today, since the copy never enters the output folder.
	It("copies the project when exclude leaves the output folder out", func() {
		site("  - from: \".\"\n    to: other\n    exclude: [\"_site/\"]\n")
		out, err := build()
		Expect(err).NotTo(HaveOccurred(), "the build failed:\n%s", out)
		Expect(filepath.Join(root, "_site/other/vendor/lib.js")).To(BeAnExistingFile())
		Expect(filepath.Join(root, "_site/other/_site")).NotTo(BeAnExistingFile())
	})
})
