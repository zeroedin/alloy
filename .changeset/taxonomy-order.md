---
type: patch
---

Two builds of the same site now give the same `sitemap.xml`. Before, the order of tag pages and other taxonomy pages could change from build to build.

Taxonomies now come in order of their name, each with its own page first and then its terms by name. For a site with a `tags` taxonomy and the tags `go`, `css` and `html`:

```
/
/tags/
/tags/css/
/tags/go/
/tags/html/
```

When more than one taxonomy has no layout, the error now always names the first by name.
