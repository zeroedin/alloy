---
type: patch
---

On a taxonomy's index page, `term.url` is now always the address of the term's page. It was `/tags/go-tips/` even when the page was somewhere else, so the link was broken on a site with a taxonomy `permalink` or with languages:

```yaml
languages:
  en:
    root: true
  fr: {}
taxonomies:
  tags:
    permalink: "/topics/:slug/"
```

`<a href="{{ term.url }}">` now gives `/topics/go-tips/` on the English index, and `/fr/topics/go-tips/` on the French one.
