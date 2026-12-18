---
type: patch
---

Builds with a Node plugin's per-page hook are faster. A page's front matter holds all of the site's global data, and a Node `onPageRendered`, `onContentTransformed` or `onFormatRendered` hook that returned the page sent it all back for every page, where Alloy read it only to throw it away. The reply now leaves `frontMatter` out. The hook still gets the page's front matter, everything else it returns still comes back, and the output doesn't change.

On a site with 838 pages, 187 KB of global data and one Node `onPageRendered` hook that returns the page, on 4 cores:

| | Build |
|---|---|
| Before | about 8.0s |
| Now | about 1.6s |
