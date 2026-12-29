package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// ── No warnings from the JSON library (issue #1815) ───────────────────
// sonic prints a warning when a program starts, if it doesn't support the Go
// version the program was built with. This fails when the tests run with such
// a version. With sonic v1.15.1 that was Go 1.27.
//
// See PLAN.md → "JSON library: sonic".

var _ = Describe("the JSON library (issue #1815)", func() {
	It("supports the Go version Alloy is built with", func() {
		dir := GinkgoT().TempDir()
		Expect(os.Mkdir(filepath.Join(dir, "content"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(dir, "alloy.config.yaml"),
			[]byte("title: T\nbaseURL: https://example.com\n"), 0o644)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(dir, "content", "index.md"),
			[]byte("---\ntitle: Home\n---\nHi\n"), 0o644)).To(Succeed())

		cmd := exec.Command(buildAlloy(), "build", "--quiet", "--no-update-check")
		cmd.Dir = dir
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Expect(err).NotTo(HaveOccurred())
		Eventually(session, 30*time.Second).Should(gexec.Exit(0))
		Expect(string(session.Err.Contents())).To(BeEmpty())
	})
})
