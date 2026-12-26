---
type: minor
---

A `permalink` that is an address on another site now stops the build. A page is part of your site, so its `permalink` has to be a path:

```
Error: permalink resolution: a.md: permalink "https://example.com/a/" must be a path, such as "/about/": "https:" at its start makes it an address on another site
  file:   content/a.md
  page:   content/a.md
```

Before, Alloy wrote that page to `_site/https:/example.com/a/`, with a broken address in `sitemap.xml`. This goes for a `permalink` in front matter or `_data.yaml`, with a template or without, and for each page that pagination makes.

**To migrate:** if a build stops with this error, change the `permalink` to a path, or use `permalink: false` for a page that shouldn't be written.

A `permalink` that starts with `//` stops the build too, since browsers read `//about/` as a site called `about`. You can get one from a pattern with an empty part: with `permalink: "/:section/:slug/"` in `content/_data.yaml`, `content/about.md` isn't in a section, so it gets `//about/`. Give that page a `permalink` of its own, or move the pattern into the `_data.yaml` of each section.
