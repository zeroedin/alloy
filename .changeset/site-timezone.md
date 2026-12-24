---
type: minor
---

A new top-level config key, `timezone`, sets the site's time zone, with an IANA name such as `America/Los_Angeles`. Nothing changes for a site that doesn't set it: a date with an offset keeps that offset, a date without one is UTC, and an unquoted TOML date without one and `"now"` use the offset that the build machine has at the time of the build.

```yaml
timezone: America/Los_Angeles
```

With it, a date written without an offset, such as `2026-05-01` or `2026-05-01 09:00:00`, means that time in the site's zone. That holds for front matter (YAML, TOML or JSON, built-in and custom fields), data files in `data/` and `_data.yaml`, and a date string given to the `date` filter. A date with an offset, such as `2026-05-02T05:00:00Z`, keeps its exact moment. Every date is shown in the site's zone: the `date` filter, `"now"`, and the `:year`, `:month` and `:day` permalink tokens.

A page with `date: 2026-05-01` and `{{ page.date | date: "%B %-d, %Y %H:%M %Z" }}`:

| | Without `timezone` | With `timezone: America/Los_Angeles` |
|---|---|---|
| `date: 2026-05-01` | May 1, 2026 00:00 UTC | May 1, 2026 00:00 PDT |
| `date: 2026-05-02T05:00:00Z` | May 2, 2026 05:00 UTC | May 1, 2026 22:00 PDT |

If you add `timezone` to an existing site, its dates without an offset move from UTC to your zone. An unquoted TOML date moves from the build machine's offset instead. A `publishDate` or `expiryDate` then takes effect at that time in your zone, and a date near midnight can move to another day, in the page and in a URL built from `:year`, `:month` and `:day`.

An unknown zone stops the build:

```
Error: validation error: timezone: unknown time zone "America/Las_Angeles"
```

Alloy now carries its own time zone database, so a zone works on a machine without one.
