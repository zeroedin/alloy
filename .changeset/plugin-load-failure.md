---
type: minor
---

**Breaking:** A plugin that fails to load now fails the build, and the error names the file and why. Before, Alloy logged a warning, built the site without the plugin and exited 0, so every filter, shortcode and hook it registered was silently missing.

With `plugins/shout.js` holding a syntax error:

```text
# before: exit 0
warning: plugin shout: eval failed: shout.js: SyntaxError: unexpected token in expression: '}'
  at shout.js:4:25
[alloy] Built 1 pages in 696ms

# now: exit 1
Error: plugin shout.js: eval failed: shout.js: SyntaxError: unexpected token in expression: '}'
  at shout.js:4:25
```

This covers a plugin with a syntax error, a Node plugin when Node isn't installed or when an import fails, a `.wasm` file that isn't WebAssembly, and a `.wasm` plugin with an `alloc` export that fails to instantiate. `alloy build` exits 1. `alloy serve` stops with exit code 1, at startup or when an edit breaks a plugin. `alloy dev` shows the error in its overlay and loads the plugin once you save the fixed file.

Two kinds of file in `plugins/` aren't plugins, so they stay a warning and the build goes on: a `.js` or `.ts` file with no `export default`, and a valid `.wasm` file with no `alloc` export. **Move helper files into a subfolder of `plugins/`,** such as `plugins/lib/`. Alloy never loads files in subfolders, and a plugin can still import them:

```javascript
// plugins/tags.js
import { tag } from "./lib/util.js";
export const runtime = "node";
export default function (alloy) {
  alloy.filter("tag", tag);
}
```

A helper left directly in `plugins/` builds as before, with a warning that names it:

```text
warning: plugin util.js: not loaded, it has no export default (move a helper file into a subfolder of plugins/): eval failed: util.js: SyntaxError: unsupported keyword: export
  at util.js:1:1
```
