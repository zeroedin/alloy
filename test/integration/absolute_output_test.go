package integration_test

import (
	"net/http"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// ── An absolute build.output (issue #1784) ────────────────────────────────
// alloy dev and alloy serve put the project's path in front of it a second
// time, so every page was a 404.
//
// See PLAN.md → "An absolute build.output (issue #1784)".

var _ = Describe("An absolute build.output (issue #1784)", func() {
	DescribeTable("serves the pages, and copies changed files there", func(command string) {
		s := newCopySite("")
		public := filepath.Join(s.root, "public")
		s.write("alloy.config.yaml", "title: X\nbaseURL: http://localhost\nbuild:\n  output: "+public+"\npassthrough:\n  - from: vendor\n    to: lib\n")
		s.write("vendor/a.js", "old")
		s.start(command, "public")

		resp, err := http.Get(s.base + "/")
		Expect(err).NotTo(HaveOccurred())
		defer resp.Body.Close()
		Expect(resp.StatusCode).To(Equal(http.StatusOK))

		s.write("vendor/a.js", "new")
		Eventually(s.read, 5*time.Second, 100*time.Millisecond).WithArguments("public/lib/a.js").Should(Equal("new"))
		Expect(filepath.Join(s.root, s.root)).NotTo(BeADirectory(), "a second output directory")
	},
		Entry("in alloy dev", "dev"),
		Entry("in alloy serve", "serve"),
	)
})
