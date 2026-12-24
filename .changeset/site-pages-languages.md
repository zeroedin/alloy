---
type: patch
---

On a multi-language site, `site.pages` is now the same list in every language: the content pages of every language, and no taxonomy pages, as on a single-language site. Before, the pages of a later language also listed the taxonomy pages of the languages before it.

With `en` as the root language, then `fr`, a `tags` taxonomy, one post tagged `news` in each language, and this layout:

```liquid
{% for p in site.pages %}{{ p.url }} {% endfor %}
```

| Page | Before | Now |
|---|---|---|
| `/post/` | `/post/ /fr/post/` | `/post/ /fr/post/` |
| `/fr/post/` | `/post/ /fr/post/ /tags/ /tags/news/` | `/post/ /fr/post/` |

If a layout finds tag pages through `site.pages`, use `taxonomies.tags` instead: it has the terms of the page's own language.
