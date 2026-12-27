---
type: patch
---

A `passthrough` entry that copies the site into itself now fails before anything is written, with an error that names the entry. Before, the copy went on copying its own copy until the path was too long, and left hundreds of nested folders in `_site`.

- **An entry without `from`,** such as one with a typo in the key:

  ```text
  Error: validation error: passthrough[1].from: missing
  ```

- **A `from` folder that has the output folder in it,** such as `"."`:

  ```text
  Error: validation error: passthrough[0].from: "." contains the output directory
  ```

To copy such a folder, leave the output folder out:

```yaml
passthrough:
  - from: "."
    to: source
    exclude: ["_site/"]
```
