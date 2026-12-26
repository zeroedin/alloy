---
type: patch
---

On a site with `languages`, `page.translations` on a paginated page now matches pages by their number: page 2 with page 2. Before, each page listed the other pages of its own language, and every page of the other languages.

For `content/en/news.md` and `content/fr/news.md`, with three pages each, `/news/page/2/` lists:

| Before | Now |
|---|---|
| `/news/`, `/news/page/3/`, `/fr/news/`, `/fr/news/page/2/`, `/fr/news/page/3/` | `/fr/news/page/2/` |

- A language that has no page with that number is left out.
- A page without pagination counts as page 1.
- Pages made one per item (`perPage: 1` with a `permalink` template) are matched by number as well, so keep the items in the same order in each language.
