---
type: minor
---

Alloy now warns about links within the site that go nowhere, such as one to a page that was deleted, moved or renamed. Every `alloy build` and `alloy serve` build, and every rebuild in `alloy dev`, checks the links in the finished pages, so links from layouts, partials, shortcodes, data and plugins count as well as those in Markdown. The build still passes:

```text
warning: broken link to /team/, from 2 pages
  / (content/index.md): /team/
  /about/ (content/about.md): /team/
warning: broken link to /blog/spring/ (a draft), from 1 page
  /about/ (content/about.md): /blog/spring/
```

- **What's checked:** the addresses in `<a>`, `<img>`, `<source>`, `<link>` and `<script>`, `srcset` included. They can be paths, relative links, or full links that start with the site's `baseURL`. Links to other sites and to a `#section` aren't checked.
- **What counts as there:** everything the build writes or copies: pages, aliases, tag pages, other formats, and files such as images and stylesheets. For a file that a plugin writes by itself, return its path as `addOutputs` from `onBeforeValidation`, or add it to `links.ignore`. `alloy dev` now keeps the paths from `addOutputs` after a rebuild too, so a page or a file that takes one shows as a conflict there, as in `alloy build`.
- **Drafts:** `alloy build` leaves them out, so a link to one is broken, and the warning says why. `alloy dev` builds them, so there the link works.

If the host serves some paths itself, such as an API or uploaded media, list how they start under `links.ignore`. Paths there are within the site, without the path of a `baseURL` such as `https://example.com/docs`. To make a broken link fail `alloy build` and `alloy serve`, set `links.failOnBroken`. For a single build, such as in CI, use `alloy build --fail-on-broken-links`. `alloy dev` only ever warns.

```yaml
links:
  ignore: ["/api/", "/media/"]
  failOnBroken: true
```

For editors and other tools:

- `.alloy/build-errors.json` has a `warnings` list next to `errors`, with an entry for each broken link: `{"stage": "links", "page": "content/about.md", "url": "/about/", "link": "/team/", "target": "/team/", "draft": false}`. `link` is as the page has it, and `target` is where it leads within the site. When broken links fail the build, `errors` has an entry with the stage `links` too.
- `.alloy/page-manifest.json` gives each page `linkedFrom`, the URLs of the other pages that link to it. A page that no other page links to doesn't have it.
