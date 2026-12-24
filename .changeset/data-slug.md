---
type: patch
---

`{{ page.slug }}` now ignores a `slug` set in a `_data.yaml`, and gives the page's own slug: its front matter `slug`, else its title, else its file name. Before, a folder's `slug` showed on every page in it, though their URLs never used it, so a link built from `page.slug` could point at a page that doesn't exist.

For example, with this `content/blog/_data.yaml`, and a `content/blog/post.md` titled "Post":

```yaml
slug: foo
permalink: "/blog/:slug/"
```

The page builds to `/blog/post/`, as before. `{{ page.slug }}` on it was `foo`, and is now `post`.

The build also warns about each `_data.yaml` that sets `slug`:

```text
warning: slug in content/blog/_data.yaml has no effect: a page's slug comes from its own front matter, its title or its file name
```

URLs don't change. If you see the warning, remove `slug` from that file. If a template read the folder's value from `page.slug`, give it another name, such as `section_slug`, and read `{{ page.section_slug }}` instead.
