package integration_test

import (
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// ── A changed file is copied as in a build (issue #1782) ──────────────────
// In alloy dev, a changed passthrough file was copied only for some forms of
// from: not for vendor/, ./vendor or a single file.
//
// See PLAN.md → "Every form of from (issue #1782)".

var _ = Describe("A changed file is copied as in a build (issue #1782)", func() {
	for _, command := range []string{"dev", "serve"} {
		DescribeTable("alloy "+command, func(passthrough, file string, copies ...string) {
			s := newCopySite("passthrough:\n" + passthrough)
			s.write(file, "old")
			s.start(command, "_site")
			all := func(body string) []string {
				var want []string
				for range copies {
					want = append(want, body)
				}
				return want
			}
			got := func() []string {
				var got []string
				for _, copied := range copies {
					got = append(got, s.read("_site/"+copied))
				}
				return got
			}
			Expect(got()).To(Equal(all("old")), "what the build copies")

			s.write(file, "new")
			Eventually(got, 5*time.Second, 100*time.Millisecond).Should(Equal(all("new")), "after an edit")

			Expect(os.Remove(filepath.Join(s.root, file))).To(Succeed())
			Eventually(got, 5*time.Second, 100*time.Millisecond).Should(Equal(all("none")), "after it's deleted")
		},
			Entry("from a folder with a slash last", "  - from: vendor/\n    to: lib\n", "vendor/a.js", "lib/a.js"),
			Entry("from a folder with ./ first", "  - from: ./vendor\n    to: lib\n", "vendor/a.js", "lib/a.js"),
			Entry("from a pattern with ./ first", "  - from: ./vendor/**/*.js\n    to: lib\n", "vendor/a.js", "lib/a.js"),
			Entry("a single file", "  - from: robots.txt\n    to: robots.txt\n", "robots.txt", "robots.txt"),
			Entry("a file in static/ that an entry for the folder above takes too",
				"  - from: .\n    to: all\n    exclude: [_site/, .alloy/]\n", "static/a.css", "a.css", "all/static/a.css"),
			Entry("a file in assets/ that an entry for the folder above takes too",
				"  - from: .\n    to: all\n    exclude: [_site/, .alloy/]\n", "assets/a.css", "a.css", "all/assets/a.css"),
		)
	}
})
