---
type: minor
---

A build error now names the file and line that failed, the page being built and the failing markup, under the same message as before:

```text
Error: template rendering: liquid render error in blog/hello.md: Liquid error: divided by 0
  file:   content/blog/hello.md:9
  page:   content/blog/hello.md
  markup: Views per day: {{ page.views | divided_by: 0 }}
```

This covers Liquid, filter and shortcode errors in layouts, partials and content, errors in the config, front matter and data files, and errors in plugin hooks. A line in a content file counts from the top of the file, front matter included. `alloy build`, `alloy serve` and `alloy dev` all print these details, each where it's known, and `alloy dev` shows them in the browser too. As before, a broken `_data.yaml` gives only a warning, which isn't listed as an error.

For editors, CI and other tools, every build and every `alloy dev` rebuild now writes `.alloy/build-errors.json`, so they don't have to parse the terminal output:

```json
{
  "version": 1,
  "errors": [
    {
      "stage": "render",
      "message": "template rendering: liquid render error in blog/hello.md: Liquid error: divided by 0",
      "file": "content/blog/hello.md",
      "line": 9,
      "page": "content/blog/hello.md",
      "markup": "Views per day: {{ page.views | divided_by: 0 }}"
    }
  ]
}
```

- `errors` is empty when the build passed. A build still stops at its first error. A rebuild in `alloy dev` can also list a problem that doesn't stop it, such as a broken data file, which stays listed until it's fixed.
- `stage` is `config`, `content`, `data`, `hook` or `render`. A hook error also has `hook`, such as `onPagesReady`, and its `file` is the plugin's.
- Paths are from the project root, with forward slashes. A field that isn't known is left out.
