---
type: patch
---

In `alloy dev`, an edit to the layout of your tag pages, or any other taxonomy's, now shows on those pages. Before, they kept the old layout until you restarted or edited a page's front matter, and every other page was rendered instead. A partial that the layout includes had the same problem.

Only the taxonomy's pages are rendered after an edit to its layout, unless other pages use that layout too.
