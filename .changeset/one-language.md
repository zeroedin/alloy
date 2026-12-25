---
type: minor
---

A site whose only language has `root: true` now builds that language at the site's root, as a site with several languages does. With this config, and pages in `content/en/`:

```yaml
languages:
  en:
    root: true
```

| | Before | Now |
|---|---|---|
| `content/en/index.md` | `/en/`, and no home page at `/` | `/` |
| `content/en/about.md` | `/en/about/` | `/about/` |
| `page.lang` and `site.language.code` | empty | `en` |
| `site.language.strings` | empty | the strings from the config |
| `collections.blog`, for `content/en/blog/` | empty | its posts |

So you can add a second language later without moving a page.

**Migration:** the site's URLs change as shown. To keep the old ones, remove `languages` from the config: the site was built as if it wasn't there. Otherwise, move what's outside `content/en/` into it, since only that folder is built now.

Nothing changes for a site that has its pages in `content/` itself, with no `content/en/` folder, or for a language without `root: true`.
