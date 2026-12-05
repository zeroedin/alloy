---
type: patch
---

In `alloy dev`, after a rebuild drops an `onContentLoaded` or `onDataCascadeReady` hook's changes, the next rebuild now re-renders every page and regenerates the taxonomy pages. A hook's changes are dropped when it fails, runs past its time limit, returns the wrong number of pages, or returns an entry that matches no page. Before, the pages rendered without the hook's fields stayed that way until they changed or `alloy dev` restarted, even once the hook worked again. The full re-render stays pending until a rebuild applies every content hook's changes. A one-shot `alloy build` is unaffected.

With a `tags` taxonomy, an `onContentLoaded` hook setting `excerpt` from each page's `html`, and a tag layout printing `{{ p.title }}={{ p.excerpt }};` for each page:

| Step in `alloy dev` | `/tags/x/` before | `/tags/x/` now |
|---|---|---|
| Start | `TAG:A=first;B=bee;` | `TAG:A=first;B=bee;` |
| The hook throws while post A's body changes to `second` | `TAG:A=;B=;` | `TAG:A=;B=;` |
| The hook works again; edit a layout only another page uses | `TAG:A=;B=;` | `TAG:A=second;B=bee;` |
