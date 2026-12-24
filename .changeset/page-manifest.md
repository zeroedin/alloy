---
type: minor
---

Every build, and every rebuild in `alloy dev`, now writes `.alloy/page-manifest.json`. It lists each page the build made, with its URL and the file to edit to change it. An editor or other tool can read it to open a page's source from its URL, or find a page's URL from its file, without repeating Alloy's permalink rules.

For a site with a post that has an alias and a JSON output, a `tags` taxonomy, and a team page paginated into two pages (one page per line here):

```json
{
  "version": 1,
  "pages": [
    {"url": "/post/", "source": "content/post.md", "aliases": ["/old/"], "outputs": ["/post/index.json"]},
    {"url": "/tags/", "source": "layouts/tags.liquid"},
    {"url": "/tags/news/", "source": "layouts/tags.liquid"},
    {"url": "/team/", "source": "content/team.md"},
    {"url": "/team/page/2/", "source": "content/team.md"}
  ]
}
```

- `source` is always a file, from the project root with forward slashes: the content file, for each page pagination makes from it too; the layout that renders a taxonomy's pages; or the plugin file for a page a plugin adds in `onPagesReady`.
- `aliases` and `outputs` appear only when a page has them. On a multilingual site, each page also has `lang`, except a page a plugin adds without `lang` in its front matter.
- Pages are sorted by URL, so the same site gives the same file. A page with `permalink: false` isn't listed. Drafts are listed in `alloy dev`, which builds them, and not in `alloy build`.
- A failed build leaves the last good file in place, and the file is never copied to the output.

There's no option to set: the file is written every time.
