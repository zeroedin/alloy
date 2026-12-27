---
type: patch
---

Alloy now warns about a link to a file with a slash at the end, such as `/logo.svg/`. A web server gives 404 for that address, although `/logo.svg` works:

```text
warning: broken link to /logo.svg/, from 1 page
  / (content/index.md): /logo.svg/
```

A link to a page's folder still works with and without the slash, such as `/about/` and `/about`. With `links.failOnBroken` or `--fail-on-broken-links`, a link like `/logo.svg/` now fails the build too.
