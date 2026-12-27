---
type: patch
---

A whole number as a page's sitemap priority now counts. With this front matter, the page's entry in `sitemap.xml` has `<priority>1.0</priority>`, as with `priority: 1.0`:

```yaml
sitemap:
  priority: 1
```

Before, the number was ignored in YAML and TOML, and the page got the `sitemap.priority` from the config, or none. It works in a folder's `_data.yaml` too.
