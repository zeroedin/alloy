---
type: patch
---

`alloy dev` and `alloy serve` now update a file for every `passthrough` entry that copies it, as a build does. Before, only the first entry whose `from` has the file counted, even when that entry's `exclude` leaves the file out:

```yaml
passthrough:
  - from: vendor
    to: lib
    exclude: ["fonts/**"]
  - from: vendor/fonts
    to: fonts
```

An edit to `vendor/fonts/brand.woff2` didn't reach `/fonts/brand.woff2` until the next build, and after you deleted the file, its copy stayed. The same went for the second copy when two entries copy one folder to two places.
