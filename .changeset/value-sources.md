---
type: minor
---

When a template fails on a line that uses your site's data, the build error now also names where each value on that line came from, so you don't have to search front matter, `_data.yaml` and data files for the one to fix:

```text
  file:   layouts/post.liquid:2
  page:   content/blog/hello.md
  markup: <p>{{ page.words | divided_by: page.wordsPerMinute }} minute read</p>
  page.words came from content/blog/hello.md, line 3
  page.wordsPerMinute came from content/blog/_data.yaml, line 2
```

- It covers `page.…`, `site.data.…` and the variable that pagination's `as` names. Only the source the page used is named: a value in both `_data.yaml` and front matter names the front matter. An object that several files add to names each of them.
- YAML files give the line. TOML, JSON and CSV give only the file.
- For a value a plugin sets, the error names the plugin and the hook: `page.updated was set by plugins/dates.js in onContentLoaded`.
- A value that isn't set anywhere, such as a field with a typo in its name, is listed too: `page.perMinute isn't set`.
- When none of the values can be traced, the error says `Alloy couldn't trace where the values on this line came from.` That's the case for a value Alloy works out itself, such as `page.url`, for data from `sources`, and for a hook that gives another result each time it runs.

The lines show in the terminal and in the browser with `alloy dev`. In `.alloy/build-errors.json`, the error has a new `values` list:

```json
"values": [
  {"name": "page.words", "file": "content/blog/hello.md", "line": 3},
  {"name": "page.wordsPerMinute", "file": "content/blog/_data.yaml", "line": 2}
]
```

A value a plugin sets has `plugin` and `hook` in place of `file` and `line`, and one that isn't set has `"unset": true`. To find that hook, Alloy can run the site's data or content hooks again after the failure, up to once for each value on the line, so what they log can show several times. A build that passes isn't affected.
