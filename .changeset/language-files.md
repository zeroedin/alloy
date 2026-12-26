---
type: patch
---

On a site with `languages`, a file next to a page, such as an image, no longer stops the build. Before, Alloy looked for `content/en/blog/pic.png` in `content/blog/`:

```text
Error: copying content passthrough blog/pic.png: stat /site/content/blog/pic.png: no such file or directory
```

Each file now goes where its language's pages go. With `en` as the root language:

| File | Copied to |
|---|---|
| `content/en/blog/pic.png` | `/blog/pic.png` |
| `content/fr/blog/pic.png` | `/fr/blog/pic.png` |

As with pages, when each language has its own folder, only files in those folders count. A file in `content/` itself isn't copied.
