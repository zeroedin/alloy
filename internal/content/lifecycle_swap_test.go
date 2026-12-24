package content_test

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/content"
)

// ── A page is expired from its expiryDate onward (issue #1554) ──────────
// An old page that expires on March 1 can share its URL with a new page
// that publishes on March 1. They must never be live together, or the build
// fails with an output path conflict. A page is live from its publishDate
// onward, and expired from its expiryDate onward, so at the moment they
// swap only the new page is live. Before, a page was expired only after its
// expiryDate, so at that exact moment both were.
//
// See PLAN.md → "1f. Content Lifecycle".

var _ = Describe("A page is expired from its expiryDate onward (issue #1554)", func() {
	swap := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	old := &content.Page{RelPath: "old.md", ExpiryDate: &swap}
	replacement := &content.Page{RelPath: "new.md", PublishDate: &swap}

	It("leaves a page out at the moment it expires", func() {
		Expect(content.FilterByLifecycle([]*content.Page{old}, swap, false)).To(BeEmpty())
	})

	It("keeps only the new page at the moment two pages swap", func() {
		Expect(content.FilterByLifecycle([]*content.Page{old, replacement}, swap, false)).To(
			Equal([]*content.Page{replacement}))
	})

	// Guards: before the swap the old page is live, and a page is live from
	// its publishDate onward, as before.
	It("keeps the page live just before it expires", func() {
		Expect(content.FilterByLifecycle([]*content.Page{old, replacement}, swap.Add(-time.Second), false)).To(
			Equal([]*content.Page{old}))
	})

	It("makes a page live at its publishDate", func() {
		Expect(content.FilterByLifecycle([]*content.Page{replacement}, swap, false)).To(
			Equal([]*content.Page{replacement}))
	})
})
