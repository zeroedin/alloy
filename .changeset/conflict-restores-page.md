---
type: patch
---

In `alloy dev`, a page comes back to its address once a conflict over it is fixed. For example, with `content/a.md` and `content/b.md`:

1. Add `permalink: /b/` to `a.md`. The browser shows the conflict, and `/b/` has page A.
2. Take the permalink out again. `/b/` has page B.

Before, `/b/` kept page A until you edited `b.md` or restarted `alloy dev`. The same goes for an alias, and for a page that you delete to fix the conflict. The broken links on page B are listed again too.
