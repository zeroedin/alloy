---
type: patch
---

In `alloy dev`, list and tag pages now show a field that an `onContentLoaded` or `onDataCascadeReady` hook builds from a page's body, such as an excerpt, after you edit only that page's body. Before, a body-only edit re-rendered just that page, so lists kept the old value until a restart. With either hook, whatever its `pages:` scope, a body edit now re-renders the whole site, as a front matter edit already did. Without those hooks, a body edit still re-renders just that page.

With a `tags` taxonomy, a hook setting `excerpt` from each page's `html`, and a tag layout printing `{{ p.title }}={{ p.excerpt }};` for each page, the tag page after changing post A's body from `first` to `second`:

| | `/tags/x/` |
|---|---|
| Before | `TAG:A=first;B=bee;` |
| Now | `TAG:A=second;B=bee;` |
