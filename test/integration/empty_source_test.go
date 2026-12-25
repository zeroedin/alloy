package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── A source with no settings (issue #1670) ─────────────────────────────
// "posts:" with nothing after it crashed the build with a nil pointer panic.
// It now means the same as "posts: {}", which stops with an error that says
// what's missing.
//
// See PLAN.md → "A source with no settings (issue #1670)".

var _ = Describe("A source with no settings (issue #1670)", func() {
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

	build := func(sources string) string {
		GinkgoHelper()
		write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\nsources:\n"+sources)
		write("content/index.md", "---\ntitle: Home\n---\nx\n")
		cmd := exec.Command(binary, "build")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		Expect(err).To(HaveOccurred())
		Expect(cmd.ProcessState.ExitCode()).To(Equal(1), string(out))
		return string(out)
	}

	It("stops with the error for a source without a type", func() {
		out := build("  posts:\n")
		Expect(out).To(ContainSubstring(`source "posts": unknown type "": use rest, graphql or plugin`))
		Expect(out).NotTo(ContainSubstring("panic"))
		Expect(out).To(Equal(build("  posts: {}\n")))
	})
})
