---
type: patch
---

In `onBeforeValidation`, a plugin can now write a path in `addOutputs` as `feed.json`, `./feed.json` or `/feed.json`: all three mean the same file. Before, Alloy took them for three different files:

- **A conflict was missed.** With a file `static/feed.json`, a plugin that added `./feed.json` or `/feed.json` passed the build, and one file could replace the other. The build now stops, as it does for `feed.json`.
- **A good link was reported as broken.** With `./feed.json`, a link to `/feed.json` gave a warning, and `links.failOnBroken` stopped the build.

`onAfterValidation` gets the path as `feed.json` in its `outputPaths` too.
