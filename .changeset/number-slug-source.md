---
type: patch
---

When a template fails on a line that uses `page.slug`, the build error now also names the plugin that set the slug when the slug is a number:

```text
  file:   layouts/default.liquid:1
  page:   content/post.md
  markup: <body id="{{ page.slug | divided_by: 0 }}">{{ content }}</body>
  page.slug was set by plugins/ids.js in onContentLoaded
```

It used to say `Alloy couldn't trace where the values on this line came from.`, although it named the plugin for a slug that is text.
