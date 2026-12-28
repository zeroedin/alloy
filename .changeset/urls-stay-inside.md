---
type: minor
---

A page's URL can no longer lead outside the output directory. A `permalink` or an alias that goes above the site's root now stops the build, before anything is deleted or written. With `permalink: /../out/` in `content/a.md`:

```text
Error: permalink resolution: a.md: permalink "/../out/" writes outside the output directory
  file:   content/a.md
  page:   content/a.md
```

Before, the build passed and wrote that page to `out/index.html`, next to `_site`. An alias such as `/../plugins/new.js` could replace a file of your own project.

This goes for every way to get a URL: `permalink` in front matter or `_data.yaml`, with a template or without, a `slug`, `aliases`, a page that a plugin adds, `pagination.path`, a taxonomy's name or `permalink`, and a language's code. `alloy dev` shows the error in the browser and keeps running.

A URL with `.` or `..` in it that stays inside is now cleaned up. With `permalink: /x/../about/`:

| | Before | Now |
|---|---|---|
| Written to | `_site/about/index.html` | `_site/about/index.html` |
| `page.url` | `/x/../about/` | `/about/` |
| `sitemap.xml` | `https://example.com/x/../about/` | `https://example.com/about/` |

So links to `/about/` work with `--fail-on-broken-links`, and another page at `/about/` is reported as a conflict.

**To migrate:** if a build stops with this error, change the URL to a path inside the site. To put files somewhere else, copy them from `_site` after the build. On a site with `languages`, a `permalink` can't leave its language's folder either: `/../about/` in `content/fr/` used to give `/about/`, and is now an error.
