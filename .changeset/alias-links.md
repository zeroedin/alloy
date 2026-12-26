---
type: patch
---

Alloy now warns about a relative link that works on a page but goes nowhere from one of its aliases. An alias has the same HTML at another address, so with `aliases: ["/who/is/this/"]`, the image `![me](me.png)` shows on `/about/` but is missing on the alias:

```text
warning: broken link to /who/is/this/me.png, from 1 page
  /who/is/this/ (content/about/index.md): me.png
```

To fix it, start the link from the root of the site: `![me](/about/me.png)`. A link that leads to the same missing address from both, such as `/gone/`, still counts once, for the page. With `links.failOnBroken` or `--fail-on-broken-links`, a link that only breaks on an alias now fails the build too.
