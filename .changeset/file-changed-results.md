---
type: patch
---

`alloy dev` now acts on what a JS plugin's `onFileChanged` hook returns, with or without Node. Before, it ignored the result, so `invalidateByDependency` never rebuilt the pages that depend on the changed files, and `restart: true` never restarted a Node plugin.

With a page hook that reads `elements/tag.txt` and declares it with `addDependencies`, and an `onFileChanged` hook that returns `{ invalidateByDependency: [...] }` for changes in `elements/`:

| Step | Before | Now |
|---|---|---|
| start, `elements/tag.txt` holds `one` | `TAG:one` | `TAG:one` |
| change `elements/tag.txt` to `two` | `TAG:one` | `TAG:two` |

`restart: true` has limits, now in the hooks docs under `onFileChanged`. It only takes effect on a change that rebuilds, so return it with `invalidateByDependency` for a passthrough file. A restart doesn't run `onDevServerStart` again. And if a restart fails, the plugin is skipped without further errors until a later restart succeeds or the next full rebuild, for example when you save a plugin file.
