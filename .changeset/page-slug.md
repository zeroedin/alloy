---
type: patch
---

`{{ page.slug }}` now gives the page's slug wherever it's read: in a template permalink, in a layout and in a list of pages. It's the same value as the `:slug` token: the front matter `slug`, else the slugified title, else the file name. Before, it was empty unless the page set `slug:` in its front matter.

`content/my-post.md`:

```yaml
---
title: My Post
layout: default
date: 2026-04-10
permalink: "/blog/{{ page.date | date: '%Y/%m' }}/{{ page.slug }}/"
---
```

Before, this page built to `/blog/2026/04/`. Now it builds to `/blog/2026/04/my-post/`.

If a template permalink uses `{{ page.slug }}` on pages without `slug:`, their URLs change to include the slug. A layout that checks `{% if page.slug %}` now always sees a value.

A number `slug`, such as `slug: 2024`, now counts as its text everywhere, including the `:slug` token, which used to skip it and use the title. With `permalink: "/blog/:year/:slug/"` in `content/blog/_data.yaml`:

```yaml
---
title: Hello There
slug: 2024
date: 2026-01-02
---
```

Before, this page built to `/blog/2026/hello-there/`. Now it builds to `/blog/2026/2024/`. If you set a number `slug` on pages under a `:slug` pattern, their URLs change to use it.
