---
layout: doc
title: Content Lifecycle
nav_weight: 60
description: "Control whether content appears in the build output using draft, future, and expiry fields in front matter."
---

Every content file has a lifecycle state that determines whether it appears in the build output. By default, all pages are published immediately. You opt into hiding content using front matter fields.

```yaml
---
title: "Upcoming Feature Announcement"
draft: true
publishDate: 2026-05-01
expiryDate: 2026-12-31
---
```

## Lifecycle fields

### draft

```yaml
draft: true
```

Draft pages are excluded from `alloy build` and `alloy serve`. They are visible in `alloy dev` so authors can preview work in progress.

In dev mode, a draft page ignores `publishDate` and `expiryDate` -- it behaves as if it were published now. Date fields are still used for sort ordering within collections.

### publishDate

```yaml
publishDate: 2026-05-01
```

Pages with a future `publishDate` are excluded from `alloy build`, `alloy serve`, and `alloy dev`. Future-dated pages are hidden everywhere until their publish date arrives. A date with no time means midnight in the site's [`timezone`](/configuration/#timezone).

To preview a future-dated page during development, start [`alloy dev` with `--datetime`](#previewing-a-date), or set `draft: true`. The draft flag overrides date filtering in dev mode.

### expiryDate

```yaml
expiryDate: 2026-12-31
```

From their `expiryDate` onward, pages are excluded from `alloy build`, `alloy serve`, and `alloy dev`. To preview an expired page, set `draft: true`, or start [`alloy dev` with an earlier `--datetime`](#previewing-a-date).

A page is live from its `publishDate` onward and expired from its `expiryDate` onward. So an old page and its replacement can share a URL: give the old one an `expiryDate` equal to the new one's `publishDate`, and they're never live together.

If a page's date passes while `alloy dev` runs, the page appears or goes away with your next edit. Lists and tag pages don't follow until you change a page's front matter, add or delete a page, or restart `alloy dev`.

## Previewing a date

`alloy dev --datetime` shows the site as it will be, or was, at a given moment:

```bash
alloy dev --datetime 2027-03-01
```

```text
Showing the site as of 2027-03-01T00:00:00Z
Serving at http://localhost:3000
```

A page with `publishDate: 2027-03-01` now shows, and one with `expiryDate: 2027-03-01` doesn't. Collections, taxonomies and pagination follow, and so does `"now"` in templates. The moment stays fixed while `alloy dev` runs. Drafts show whatever their dates, unless you pass `--no-drafts`. Plugins keep the real time.

| Format | Example |
|---|---|
| Date | `2027-03-01` |
| Date and time | `"2027-03-01 09:00:00"` |
| Date, time and offset | `2027-03-01T09:00:00-07:00` or `2027-03-01T16:00:00Z` |

A value without an offset is read in the site's [`timezone`](/configuration/#timezone), or UTC without one. `alloy build` and `alloy serve` don't take `--datetime`: they always use the real time.

## Behavior by build mode

With `--datetime`, `alloy dev` works out "future" and "past" from the moment you give it.

| State | `alloy build` | `alloy serve` | `alloy dev` |
|---|---|---|---|
| Published (default) | Included | Included | Included |
| `draft: true` | Excluded | Excluded | Included |
| Future `publishDate` | Excluded | Excluded | Excluded |
| Past `expiryDate` | Excluded | Excluded | Excluded |
| `draft: true` + future date | Excluded | Excluded | Included |
| `draft: true` + past expiry | Excluded | Excluded | Included |

The default state is published. If `draft` is false or absent, and `publishDate` is not set or is in the past, the page appears in the output immediately.

## Collections and pagination interaction

Lifecycle filtering affects collections and pagination:

- **Drafts** are excluded from `collections.*` in build and serve mode. They are included in dev mode, so authors can preview paginated lists with draft content.
- **Future `publishDate`** pages are excluded from `collections.*` in all modes.
- **Past `expiryDate`** pages are excluded from `collections.*` in all modes.

Pagination always operates on the post-filtered collection. Lifecycle filtering runs first, then [pagination](/content/pagination/) chunks the remaining items:

```
47 articles total
 3 drafts
--
44 articles in build mode → 5 pages of 10
47 articles in dev mode   → 5 pages of 10
```

## Content processing pipeline

Every published page moves through these stages in order:

### Phase 0 -- Pre-build validation

1. **Config load** -- Parse `alloy.config.yaml`, merge CLI flags.
2. **Content discovery** -- Walk `content/`, identify content files by extension.
3. **Front matter extraction** -- Parse metadata from each file. Fast: reads only the metadata block, not the body.
4. **Data cascade assembly** -- Load global data (`data/`), directory data (`_data.yaml`), merge with front matter. See [Data Cascade](/content/data-cascade/).
5. **Output path computation** -- Compute every output URL from [permalinks](/content/permalinks/), aliases, pagination, and taxonomy rules.
6. **Conflict detection** -- Check for duplicate output paths across all sources. Fail fast before any rendering work.

### Phase 1 -- Content rendering

7. **Taxonomy collection** -- Build taxonomy maps from page front matter.
8. **Pagination expansion** -- Generate virtual pages from [pagination](/content/pagination/) templates.
9. **Content transformation** -- Markdown to HTML (via goldmark). Template tags (`{{ }}`, `{% %}`) pass through the Markdown parser and are evaluated.
10. **Template resolution** -- Match each page to its layout.
11. **Content template rendering** -- Evaluate template tags in the content body with page data and site data.
12. **Layout rendering** -- Inject rendered content into the resolved layout as `{{ content }}`.

Between rendering and output, an optional [config-driven SSR](/experimental/ssr/) phase runs when an `ssr:` block is configured -- pages with custom elements are piped through an external command for Declarative Shadow DOM expansion. This is an experimental feature, skipped by default and during `alloy dev`.

### Phase 2 -- Output

13. **Asset copy** -- Copy `assets/` files to `_site/`.
14. **Static and passthrough copy** -- Copy `static/` files and passthrough mappings.
15. **Output writing** -- Write all final HTML to `_site/`.

