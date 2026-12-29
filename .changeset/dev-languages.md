---
type: patch
---

After an edit in `alloy dev`, a multi-language site is now what `alloy build` makes from the same files. Before, a rebuild ignored the languages. With `en` as the root language, `fr`, and `permalink: "/news/:slug/"` in each language's `blog/_data.yaml`:

| Edited page | Before, written to | Now, written to |
|---|---|---|
| `content/en/about.md` | `/en/about/`, and `/about/` kept the old text | `/about/` |
| `content/fr/blog/post.md` | `/news/post/`, over the English post | `/fr/news/post/` |

`page.lang` was also empty on every page that a rebuild rendered.

As with one language, an edit renders only the pages that need it. A page's translations are rendered with it when its front matter or its folder's `_data.yaml` changes, and when you add or delete it, because they can show its title and link to it. After a change to its text only, they aren't.
