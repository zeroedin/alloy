---
type: minor
---

An object in front matter or a folder's `_data.yaml` now wins over a data file with the same name, as [the docs say](https://alloyssg.dev/content/data-cascade/#merge-rules). The two merge, and the higher level's keys win. Before, the data file won. With this `data/author.yaml`:

```yaml
name: Data Author
role: editor
```

and this front matter:

```yaml
author:
  name: Ana
```

`{{ page.author.name }}, {{ page.author.role }}` gives `Ana, editor`. Before, it gave `Data Author, editor`.

- **An object also replaces** a list or a single value with the same name at a lower level.
- **`site.data` stays as it is:** `site.data.author.name` is still `Data Author`.
- **A data file named like a setting,** such as `data/pagination.yaml`, no longer turns off `pagination` in front matter.

**To migrate:** look for objects in front matter and `_data.yaml` that have the name of a data file. If a page should show the data file's values, read them from `site.data`, or rename one of the two. A loop over a merged object goes through its keys in alphabetical order, as it does for any object in front matter.
