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

After each full rebuild, `alloy dev` loads the plugins again, runs each one's `onDevServerStart` hook once, and closes the ones it replaces, Node processes included. A filter, shortcode or hook a plugin registers inside `onDevServerStart` now works, at startup and after a reload; before, such a hook never ran, and a Node plugin's filter or shortcode was never found. Still, register them when the plugin loads where you can, and use `onDevServerStart` only to prepare data, which a full build never runs: one registered after the plugin timeout can stall or crash `alloy dev` (see "Register when the plugin loads" in the hooks docs). If a reload fails, the error shows in the browser overlay and the next change rebuilds the site and loads the plugins again. Ctrl-C stops `alloy dev` promptly even while a plugin load never finishes, and leaves no Node process behind.

That includes a JS plugin running without Node or a `.wasm` plugin whose code loops forever. To make that possible, `alloy dev` runs those plugins in a mode where they can be stopped, which makes their code slower than in `alloy build`: in a measurement, a simple filter call took about twice as long, and a filter that loops heavily about eight times as long. Plugin loads took about the same time. Node plugins and `alloy build` are unchanged.
