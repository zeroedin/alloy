---
type: patch
---

`alloy dev` and `alloy serve` now update a changed `passthrough` file whatever way `from` is written:

```yaml
passthrough:
  - from: ../design-system/dist
    to: elements
  - from: ./vendor/
    to: lib
  - from: robots.txt
    to: robots.txt
```

In `alloy dev`, a file in a folder outside the project, or in one written with `./` or a last `/`, stayed as it was in the output until a restart. In both, so did a single file such as `robots.txt`.

`alloy dev` now also updates:

- a file that's in both a `watch` entry and a `passthrough` entry,
- a file that an entry for a folder above `static/`, `assets/` or `content/` copies too, such as `from: .`,
- a file in `static/` or `assets/` when `structure` has that folder as `./public` or `../public`.

With `from: .` or a pattern such as `*.txt`, neither server rebuilds the site over and over anymore.
