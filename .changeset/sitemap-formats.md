---
type: patch
---

`sitemap: false` and `sitemap: true` now also work in a TOML or JSON config. Before, they stopped the build:

```text
Error: loading config: parsing config TOML: toml: line 3 (last key "sitemap"): type mismatch for config.SitemapConfig: expected table but found bool
```

To build a site without `sitemap.xml`, set this in `alloy.config.toml`:

```toml
sitemap = false
```

or this in `alloy.config.json`:

```json
{ "sitemap": false }
```
