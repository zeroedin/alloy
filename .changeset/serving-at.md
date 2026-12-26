---
type: patch
---

`alloy dev` and `alloy serve` now say `Serving at` once they watch your files, so every change after that line shows. Before, the line came a little too early, and a change right after it could be missed: the browser kept the old page until you saved the file again. In `alloy dev`, a slow `onDevServerStart` hook could make that gap last seconds.
