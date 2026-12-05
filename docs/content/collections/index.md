---
layout: doc
title: Collections
nav_weight: 10
description: "How Alloy automatically groups content into collections from your directory structure, with no manual registration required."
---

Collections group related content pages so templates can iterate, sort, and filter them. Alloy creates collections automatically from your content structure -- no manual registration required.

```yaml
# content/blog/_data.yaml
permalink: "/:year/:month/:slug/"
```

Any section whose `_data.yaml` permalink pattern contains date tokens (`:year`, `:month`, `:day`) becomes a collection. The pages under `content/blog/` are now available in templates as `collections.blog`.

## Directory-Based Collections

Collections follow from your content directory structure. A directory with a date-based permalink pattern in its `_data.yaml` collects all child pages:

```
content/
  blog/
    _data.yaml          # permalink: "/:year/:month/:slug/"
    first-post.md       # -> collections.blog
    second-post.md      # -> collections.blog
    2024/
      archived.md       # -> collections.blog (subdirectories inherit)
  docs/
    getting-started.md  # not a collection (no date-based permalink)
```

Regular directories without date-based permalink patterns are just pages, not collections. To group non-blog pages across sections, use [taxonomies](/collections/taxonomies/).

## Config-Declared Collections

A section without a date-based permalink can still become a collection by declaring it in the site config. Any section named under `collections:` collects its child pages, exactly like a date-based section:

```yaml
# alloy.config.yaml
collections:
  releases:
    sortBy: "date"
    order: "desc"
```

```
content/
  releases/
    index.md        # section index (not a collection member)
    v1.0.0.md       # -> collections.releases
    v1.1.0.md       # -> collections.releases
```

This is how a release notes section, a changelog, or a project portfolio becomes iterable as `collections.releases` without date tokens in its URLs.

In both kinds of collections, the section's own `index.md` is a container, not a member -- it does not appear in the collection. Page bundles (`releases/v1.0.0/index.md`) are members.

## Iterating Collections

Loop through a collection in your templates to build index pages, feeds, or navigation:

```liquid
{% for post in collections.blog %}
  <article>
    <h2><a href="{{ post.url }}">{{ post.title }}</a></h2>
    <time>{{ post.date | date: "%B %d, %Y" }}</time>
    <p>{{ post.summary }}</p>
  </article>
{% endfor %}
```

Each item in the collection is a page object with all the usual properties: `url`, `title`, `date`, `summary`, and any custom front matter fields.

## Default Sort Order

Collections sort by **date descending** (newest first). When two pages share the same date, the full datetime is compared. If the datetime is identical or no time component is provided, the file path is the tiebreaker, A to Z (`blog/a/z.md` before `blog/b/a.md`). Pages without a date sort after all dated pages, ordered by file path.

Sort is deterministic across builds.

## Custom Sort Order

Override the default sort for a collection in your site config:

```yaml
# alloy.config.yaml
collections:
  blog:
    sortBy: "date"
    order: "desc"
```

You can sort by any front matter field. For a portfolio sorted by a custom `order` field:

```yaml
collections:
  projects:
    sortBy: "order"
    order: "asc"
```

Other fields compare as the `sort` filter compares them (see [Numeric Sort Rules](#numeric-sort-rules)), so `2` comes before `10`. Pages without the field go last in both orders, and ties go by file path. `order` must be `"asc"` or `"desc"`. Anything else fails the build:

```
Error: validation error: collections.guides.order must be "asc" or "desc" (got "newest")
```

## Sorting in Templates

Sort inline using built-in array filters:

```liquid
{% assign alphabetical = collections.blog | sort: "title" %}
{% assign by_author = collections.blog | sort: "author" %}
{% assign recent = collections.blog | sort: "date" | reverse %}
```

The `sort` filter is numeric-aware. Values like `order: 1, 2, 10, 20` sort correctly as numbers, not as strings (`1, 10, 2, 20`).

### Numeric Sort Rules

- Numbers come first, smallest first: integers and floats, including negatives and fractions (`-3`, `1.5`, `10`), and strings of digits only, however long (`"10"`)
- A string with a sign, a dot or any other character (`"-1"`, `"1.5"`, `"1a"`) isn't a number. It sorts as text, after every number
- Numbers compare by their exact value, however large, integers and floats alike: `9007199254740992` and `9007199254740992.0` are equal, and `9007199254740993` comes after both
- An unquoted front matter integer past 18446744073709551615 (2^64 − 1) is read as a float whenever it can be (up to roughly 1.8 × 10^308), which keeps only about 16 significant digits before any sorting: `18446744073709551616` and `18446744073709551617` become the same float and compare as equal. One too large to read as a float stays a string of digits and sorts by every digit. Quote such numbers (`"18446744073709551617"`) to sort by every digit
- `-.inf` comes before every other number and `.inf` after them. `.nan` comes after every other number, before text
- Everything else sorts as text, in byte order (`"B"` before `"a"`)
- Nil or missing values sort to the end

So `weight: 2`, `weight: "10"` and `weight: "1a"` sort as `2, 10, 1a`, in whatever order the pages come. A collection with `sortBy: "weight"` and `order: "desc"` reverses that: text first, Z to A, then numbers, largest first. Missing values stay last.

## Filtering Collections

Use the `where` filter to narrow a collection by any front matter field:

```liquid
{% assign featured = collections.blog | where: "featured", true %}
{% for post in featured %}
  <a href="{{ post.url }}">{{ post.title }}</a>
{% endfor %}
```

Combine with other filters:

```liquid
{% assign recent_tutorials = collections.blog
    | where: "category", "tutorial"
    | sort: "date"
    | reverse %}
```

## Collection Lifecycle

Collections interact with [content lifecycle](/content/) rules:

- **Drafts** (`draft: true`): excluded from collections in `alloy build` and `alloy serve`, included in `alloy dev`
- **Future publish dates**: excluded from collections everywhere until the date arrives
- **Expired content**: excluded from collections everywhere

Lifecycle filtering happens before pagination. A paginated list of 47 articles with 3 drafts produces pages based on 44 items in build mode, but may differ in dev mode where drafts are included.

## In `alloy dev`

When a site has a collection or a taxonomy, changing a page's front matter, or adding or removing a page, re-renders the whole site, so list pages and tag pages show the change without a restart. An edit that changes only a page's body re-renders just that page, plus any content page that declared it as a dependency. If a plugin has an `onContentLoaded` or `onDataCascadeReady` hook, a body edit re-renders the whole site too, since the hook can build a field from the body, such as an excerpt, that lists show. On a site with neither, every edit works that way, so a page that lists others through `site.pages` (a nav menu, for example) and didn't declare the edited page as a dependency keeps the old values until that page is re-rendered (when you edit it, for example) or the next full rebuild, such as a restart of `alloy dev`.

If an `onContentLoaded` or `onDataCascadeReady` hook fails during an `alloy dev` rebuild (it throws, runs past its time limit, or returns the wrong pages), that rebuild's pages come out without what the hook adds. The next rebuild then re-renders the whole site, and keeps doing so until the hooks run cleanly again, so no page is left without the hook's fields.

## Accessing All Pages

All published pages are available as `site.pages` regardless of whether they belong to a collection:

```liquid
{% for page in site.pages %}
  <a href="{{ page.url }}">{{ page.title }}</a>
{% endfor %}
```

## Related

- [Taxonomies](/collections/taxonomies/) -- cross-cutting groups via tags, categories, and custom keys
- [Lifecycle Events](/hooks/) -- hooks that fire during collection building
- [Data Cascade](/content/) -- how `_data.yaml` drives collection creation
