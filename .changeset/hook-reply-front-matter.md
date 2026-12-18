---
type: patch
---

Builds are faster on sites with a Node plugin that uses an `onPageRendered`, `onContentTransformed` or `onFormatRendered` hook, such as an SSR plugin. The more global data the site has in `data/`, the bigger the gain. You don't need to change anything: your hooks get the same page, can return the same thing, and the site's output is the same.
