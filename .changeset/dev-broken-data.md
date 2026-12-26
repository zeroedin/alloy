---
type: patch
---

When a data file breaks while `alloy dev` runs, the browser now shows the error, with the file and the line. Before, only the terminal had a warning, the rebuild reported `rebuild complete`, and the browser showed nothing.

The pages still show the last good data, as before. The error stays until the data loads again, because the file is fixed or deleted, whatever else you edit in the meantime. On a site with `languages`, where every rebuild is a full one, the rebuild fails instead: no page changes until the file is fixed. It's in `.alloy/build-errors.json` too:

```json
{
  "version": 1,
  "errors": [
    {
      "stage": "data",
      "message": "data directory /site/data: parsing YAML /site/data/team.yaml: yaml: line 1: did not find expected ',' or ']'",
      "file": "data/team.yaml",
      "line": 2,
      "markup": "role: [editor"
    }
  ]
}
```

The same goes for other errors in the data files, such as two files with the same name and different extensions.
