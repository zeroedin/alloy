---
type: patch
---

`outputs` and `aliases` now work on a page with `pagination`. Before, they did nothing there, with no warning. For a list of three team members, two to a page:

```yaml
# content/list.md front matter
pagination:
  data: site.data.team
  perPage: 2
  as: members
outputs: ["html", "json"]
aliases: ["/old-list/"]
```

Alloy now writes:

```
_site/list/index.html
_site/list/index.json
_site/list/page/2/index.html
_site/list/page/2/index.json
_site/old-list/index.html
```

- **`outputs`:** every page has every format.
- **`aliases`:** an alias is one URL, so it gets a copy of the first page only.

If one of your paginated pages already has these settings, its next build can fail where it passed before, as it does for any other page: when a format has no layout, such as `default.json.liquid`, or when another page already has the alias as its URL.
