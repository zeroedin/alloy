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

If a layout links to tag pages it finds in `site.pages`, build the links from `taxonomies.tags` instead. It has the tags of the page's own language, each with its content pages:

```liquid
{% for tag in taxonomies.tags %}
<a href="{% if site.language.code != "en" %}/{{ site.language.code }}{% endif %}/tags/{{ tag[0] | slugify }}/">{{ tag[0] }}</a>
{% endfor %}
```

On `/fr/post/`, this gives `<a href="/fr/tags/news/">news</a>`. It fits a taxonomy without its own `permalink`, and tags with only plain letters, digits, spaces and hyphens. For other tags, such as `Node.js`, `slugify` can give a different address than the tag page has.
