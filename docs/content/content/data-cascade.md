---
layout: doc
title: Data Cascade
nav_weight: 30
description: "How Alloy merges global data, directory data, front matter, and plugin hooks into the data available on every page."
---

The data cascade is how Alloy assembles the data available to each page. Three levels of data merge together using deep-merge, with later levels overriding earlier ones:

```
1. Global data       (data/*.yaml, data/*.json)
2. Directory data    (_data.yaml -- cascades into subdirectories)
3. Front matter      (per-file YAML/TOML/JSON block)
```

**Front matter always wins** over directory data, which always wins over global data.

Plugins can also mutate page data at specific hook points during the build. See [Plugin hooks](#plugin-hooks) below.

## Quick example

Given this project structure:

```
data/
├── author.yaml
└── theme.yaml

content/
├── _data.yaml
├── index.md
└── blog/
    ├── _data.yaml
    └── first-post.md
```

With these values:

```yaml
# data/author.yaml
name: "Acme Corp"
role: "Publisher"

# data/theme.yaml
color: "light"

# content/_data.yaml
layout: "default"
author:
  name: "Blog Team"

# content/blog/_data.yaml
layout: "post"
permalink: "/:year/:month/:slug/"

# content/blog/first-post.md, front matter
title: "Hello World"
date: 2026-01-15
author:
  name: "Alice"
```

The page `content/blog/first-post.md` sees:

| Key | Value | Source |
|---|---|---|
| `page.author.name` | `"Alice"` | Front matter (wins over directory and global) |
| `page.author.role` | `"Publisher"` | `data/author.yaml` (no override) |
| `page.layout` | `"post"` | `blog/_data.yaml` (wins over parent `_data.yaml`) |
| `page.theme.color` | `"light"` | `data/theme.yaml` (no override) |
| `page.title` | `"Hello World"` | Front matter |

A data file's name is the key its values go under, so `author.yaml` gives `page.author`. Front matter that sets only `author.name` keeps the `role` from the data file. `site.data.author` is the data file as it is: its `name` is still `"Acme Corp"`.

## Directory data with `_data.yaml`

Place a `_data.yaml` file in any content directory to set default metadata for all pages in that directory and its subdirectories.

```yaml
# content/blog/_data.yaml
layout: post
permalink: "/:year/:month/:slug/"
tags: ["blog"]
```

Every page under `content/blog/` inherits these values. A page's own front matter can override any of them.

`slug` is the exception: it can only be set in a page's own front matter. In a `_data.yaml` it has no effect, and the build warns about it:

```text
warning: slug in content/blog/_data.yaml has no effect: a page's slug comes from its own front matter, its title or its file name
```

`alloy dev` picks up a `_data.yaml` edit without a restart: adding, changing or deleting one re-renders every page in that folder and its subfolders. Other pages that list those pages, and tag pages, keep the old values, such as an old link after you change `permalink`. Restart `alloy dev` to update them.

### Inheritance across directories

Directory data cascades into all descendant directories, not just immediate children. A `_data.yaml` at a parent level applies until a deeper `_data.yaml` overrides it:

```
content/_data.yaml                # layout: "default"
content/blog/_data.yaml           # layout: "post"   -- overrides parent
content/blog/2026/_data.yaml      # adds: featured: true
```

A page at `content/blog/2026/march/update.md` inherits from the nearest ancestor `_data.yaml`. The lookup walks upward through `blog/2026/march/`, `blog/2026/`, `blog/`, then `content/` until it finds a `_data.yaml`. Most directories will not have their own `_data.yaml` -- they rely entirely on ancestor inheritance.

### Merge example

```yaml
# content/_data.yaml
layout: default
meta:
  og_type: "website"
  twitter_card: "summary"
scripts: ["analytics.js"]
```

```yaml
# content/blog/_data.yaml
layout: post
meta:
  og_type: "article"
```

A page in `content/blog/` sees:

- `layout` = `"post"` (child overrides parent)
- `meta.og_type` = `"article"` (deep-merged, child wins)
- `meta.twitter_card` = `"summary"` (deep-merged, inherited from parent)
- `scripts` = `["analytics.js"]` (inherited, no override in child)

## Merge rules

**Objects are deep-merged.** Nested keys merge recursively. A child `_data.yaml` or front matter block only needs to specify the keys it wants to override -- everything else is inherited.

**Arrays are replaced, not concatenated.** This is predictable but requires awareness:

```yaml
# content/blog/_data.yaml
scripts: ["analytics.js"]

# content/blog/my-post.md front matter
scripts: ["custom.js"]

# Result: scripts = ["custom.js"]
# NOT ["analytics.js", "custom.js"]
```

To include values from both levels, list all values in the overriding array.

**Front matter always wins** over directory data, which always wins over global data. Within the directory chain, the deepest (nearest to the page) `_data.yaml` wins for any given key.

When a template fails on one of these values, [the build error says which file it came from](/cli/#where-a-value-came-from).

## Global data

Files in the `data/` directory are loaded into `site.data.*` and available to every template. See [Data Files](/content/data-files/) for details on formats and external data sources.

Global data sits at the bottom of the cascade -- it provides site-wide defaults that any directory or page can override.

## Performance

Global and directory data are loaded once and shared across all pages. Each page gets its own map with one entry for every top-level key from global data, directory data and its front matter. Those entries point to the shared values; they are not copies. When a key holds an object at more than one level, the page gets a new object for that key with the levels merged.

So memory grows with the number of top-level keys, not with the size of the data. Each file or folder directly in `data/` adds one key, named after it. Merged objects are the exception: a page that overrides part of a shared object gets its own copy of that object's entries, so a large object that many pages override costs memory on each of those pages. In a build of 3,000 pages, a 50KB `_data.yaml` with 42 top-level keys raised peak memory from about 40MB to about 51MB. The same data under one top-level key, or in a global data file, added nothing measurable. With that one key, when every page overrode a single value inside it, peak memory rose to about 65MB.

## Plugin hooks

Plugins can add pages before the build sorts them into lists, and change page data at two points after. Unlike the cascade levels above, hooks do not deep-merge -- `onContentTransformed` and `onContentLoaded` replace the page's front matter with whatever the plugin returns. These are advanced use cases; most sites only need the three cascade levels.

**`onPagesReady`**: Fires before taxonomy collection. Plugins can add virtual pages, and the front matter they give them takes part in taxonomy grouping. It can't change a page that's already there. A page joins tag and collection lists by its own front matter, so to move it to another list, change its file. To change what an existing page shows, use `onContentTransformed` or `onContentLoaded`: they run after the lists are built, so a change there doesn't move the page.

**`onContentTransformed`**: Fires after Markdown rendering, per-page. Plugins can modify a page's front matter, rendered HTML, and TOC data.

**`onContentLoaded`**: Fires after all content rendering, batch-level. Plugins can modify `frontMatter` and `html` across all pages. Changes here win over everything else since they run last.

## Using cascade data in templates

All cascaded data is available in templates through the `page` and `site` objects:

```liquid
<h1>{{ page.title }}</h1>
<p>By {{ page.author.name }}</p>

{% if page.tags %}
  {% for tag in page.tags %}
    <span class="tag">{{ tag }}</span>
  {% endfor %}
{% endif %}

<p>Theme: {{ site.data.theme.color }}</p>
```

The data cascade is resolved before template rendering. By the time your template runs, `page.layout`, `page.tags`, and every other field reflect the fully merged result of global data, directory data, and front matter.
