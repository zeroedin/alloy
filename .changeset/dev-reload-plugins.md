---
type: patch
---

`alloy dev` now keeps an edited plugin after you edit a page. Saving a plugin rebuilt the site with the new code, but the next content edit rendered with the plugin as it was when `alloy dev` started. A plugin that was broken at startup and fixed later lost its filters, shortcodes and hooks again on the next content edit.

With `plugins/mark.js` registering a filter `mark` and a page rendering `{{ "x" | mark }}`:

| Step | Before | Now |
|---|---|---|
| start, the filter returns `"OLD-" + s` | `OLD-x` | `OLD-x` |
| edit the plugin to return `"NEW-" + s` | `NEW-x` | `NEW-x` |
| then edit the page | `OLD-x` | `NEW-x` |

After each full rebuild, `alloy dev` loads the plugins again, runs each one's `onDevServerStart` hook once, and closes the ones it replaces, Node processes included. If that reload fails, the error shows in the browser overlay and the next change rebuilds the site and loads the plugins again. Ctrl-C stops `alloy dev` promptly even while a plugin load never finishes, and leaves no Node process behind.
