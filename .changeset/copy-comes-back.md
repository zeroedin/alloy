---
type: patch
---

In `alloy dev`, a copied file now comes back once a page no longer uses its address. Say a site has `static/feed.xml`, and you give a page this front matter:

```yaml
permalink: /feed.xml
```

`alloy dev` reports the conflict, and `/feed.xml` shows the page. Before, it went on showing the page after you removed the `permalink` or deleted the page, until a restart. Now it's the file again. The same goes for a file in `assets/`, a `passthrough` file and a file next to your pages in `content/`.
