---
type: minor
---

On a site with `languages`, pages made one per item (`perPage: 1` with a `permalink` template) now get their language's prefix, as every other page does. `pagination.first`, `last`, `previousPage` and `nextPage` get it too.

Take this page in `content/fr/team.md`:

```yaml
pagination:
  data: site.data.team
  perPage: 1
  as: member
permalink: "/team/{{ member.slug }}/"
```

| | Before | Now |
|---|---|---|
| `content/fr/team.md` | `/team/ana/` | `/fr/team/ana/` |

Before, the same page in two languages stopped the build:

```text
Error: output path conflicts detected (2):
  team/ana/index.html is claimed by:
    1. content/en/team.md
    2. content/fr/team.md
```

The URLs of a language with `root: true` stay the same.

**Migration:** the URLs of these pages change in every language without `root: true`, so update links to them, or add redirects. If a permalink has the prefix written in it, such as `/fr/team/{{ member.slug }}/`, remove it there. Otherwise the page gets it twice.
