---
type: patch
---

When a page moves or is deleted, `alloy dev` now deletes its files at the old address. Say you change a page's permalink while `alloy dev` runs:

```yaml
permalink: /first/
aliases: [/old/]
```

to

```yaml
permalink: /moved/
```

Now `/first/` and `/old/` show the 404 page, as they will on the site you publish. Before, both went on showing the old page until a restart. The same goes for a page's other formats, such as `/first/index.json`.

A file stays when something else uses its address now, such as another page or a file in `static/`.
