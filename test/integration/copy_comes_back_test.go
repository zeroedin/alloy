package integration_test

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// ── A copied file comes back (issue #1783) ────────────────────────────────
// When a page left the address of a copied file, alloy dev kept the page's
// HTML there until a restart.
//
// See PLAN.md → "A copied file's address after a conflict (issue #1783)".

var _ = Describe("A copied file comes back when a page leaves its address (issue #1783)", func() {
	const page = "---\ntitle: A\nlayout: default\n%s---\nthe page\n"

	DescribeTable("in alloy dev", func(file string) {
		s := newCopySite("passthrough:\n  - from: vendor\n    to: .\n")
		s.write("vendor/other.txt", "x")
		s.write(file, "the file")
		s.write("content/a.md", fmt.Sprintf(page, ""))
		s.start("dev", "_site")
		output := func() string { return s.read("_site/feed.xml") }
		Expect(output()).To(Equal("the file"))

		s.write("content/a.md", fmt.Sprintf(page, "permalink: /feed.xml\n"))
		Eventually(output, 10*time.Second, 100*time.Millisecond).Should(ContainSubstring("the page"))
		s.write("content/a.md", fmt.Sprintf(page, ""))
		Eventually(output, 10*time.Second, 100*time.Millisecond).Should(Equal("the file"), "after the page moves back")

		s.write("content/b.md", fmt.Sprintf(page, "permalink: /feed.xml\n"))
		Eventually(output, 10*time.Second, 100*time.Millisecond).Should(ContainSubstring("the page"))
		Expect(os.Remove(filepath.Join(s.root, "content/b.md"))).To(Succeed())
		Eventually(output, 10*time.Second, 100*time.Millisecond).Should(Equal("the file"), "after the page is deleted")
	},
		Entry("a file in static/", "static/feed.xml"),
		Entry("a file in assets/", "assets/feed.xml"),
		Entry("a passthrough file", "vendor/feed.xml"),
	)
})
