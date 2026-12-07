---
type: patch
---

A plugins folder that exists but can't be read now fails the build, and the error names the folder and why. Before, Alloy logged a warning, built the site without its plugins and exited 0. This happened when `plugins` was a file instead of a folder, a symlink that loops, or a folder without read permission. A site with no plugins folder still builds as before.

With `plugins` a file instead of a folder:

```text
# before: exit 0
warning: plugin discovery: reading plugins directory: open /my-site/plugins: not a directory
[alloy] Built 1 pages in 1ms

# now: exit 1
Error: reading plugins folder: open /my-site/plugins: not a directory
```

`alloy serve` stops with exit code 1, and `alloy dev` shows the error in its overlay until the folder is fixed, as for a plugin that fails to load.
