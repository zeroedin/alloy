---
type: patch
---

`alloy dev` now shows a change to a file next to your pages in `content/`, such as an image, a stylesheet or a whole HTML document. Before, after an edit to `content/blog/chart.svg`, the terminal said `rebuild complete`, but `/blog/chart.svg` stayed as it was until a restart. A new file gave a 404, and a deleted one was still there.
