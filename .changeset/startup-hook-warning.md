---
type: patch
---

`alloy dev` now warns right away when an `onDevServerStart` hook runs past its time limit (`plugins.timeout`, 5 seconds by default), both at startup and when it loads an edited plugin again:

```text
warning: plugins/h.js: onDevServerStart ran past its limit of 5000ms (plugins.timeout); alloy dev waits until it ends
```

With a JavaScript plugin, `alloy dev` can't go on before the hook ends, so a hook that never ends used to stop it without a word. With a `.wasm` plugin it goes on, and the warning leaves out the last part.

Before, a slow hook gave a warning only with the next rebuild, again with each one after that, and without the plugin's name.
