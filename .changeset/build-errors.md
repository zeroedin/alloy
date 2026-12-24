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

This covers Liquid, filter and shortcode errors in layouts, partials and content, errors in front matter and data files, and errors in plugin hooks. A line in a content file counts from the top of the file, front matter included. `alloy build`, `alloy serve` and `alloy dev` all print these details, each where it's known, and `alloy dev` shows them in the browser too. A broken data file still only gives a warning when `alloy dev` rebuilds, and a broken `_data.yaml` only ever gives a warning, so neither is listed as an error then.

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

- `errors` is empty when the build passed. A build still stops at its first error.
- A mistake in the config stops Alloy before the build starts. The file then isn't written, and keeps the result of the build before: use the exit status to tell whether `alloy build` passed.
- `stage` is `content`, `data`, `hook` or `render`. A hook error also has `hook`, such as `onPagesReady`, and its `file` is the plugin's.
- Paths are from the project root, with forward slashes. A field that isn't known is left out.
