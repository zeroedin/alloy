---
type: patch
---

After an edit in `alloy dev`, a multi-language site is now what `alloy build` makes from the same files. Before, a rebuild ignored the languages. With `en` as the root language, `fr`, and `permalink: "/news/:slug/"` in each language's `blog/_data.yaml`:

| Edited page | Before, written to | Now, written to |
|---|---|---|
| `content/en/about.md` | `/en/about/`, and `/about/` kept the old text | `/about/` |
| `content/fr/blog/post.md` | `/news/post/`, over the English post | `/fr/news/post/` |

`page.lang` was also empty on every page that a rebuild rendered.

On a site with `languages` in its config, every rebuild in `alloy dev` is now a full one. So after each edit, Alloy loads the plugins again and fetches every source without `cache` again. To keep a source from being fetched each time, give it a `cache` time. Changing only a static, asset or passthrough file still just copies it.
