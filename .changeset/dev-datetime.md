---
type: minor
---

`alloy dev --datetime` shows the site as it will be, or was, at a given moment, so you can check a page before its `publishDate` or after its `expiryDate`:

```
$ alloy dev --datetime 2027-03-01
Showing the site as of 2027-03-01T00:00:00Z
Serving at http://localhost:3000
```

Pages are filtered against that moment, and collections, taxonomies and pagination follow. `"now"` in templates is that moment too. It stays fixed while `alloy dev` runs. Drafts are shown as before, whatever their dates. Plugins keep the real time.

| Format | Example |
|---|---|
| Date | `2027-03-01` |
| Date and time | `"2027-03-01 09:00:00"` |
| Date, time and offset | `2027-03-01T09:00:00-07:00` or `2027-03-01T16:00:00Z` |

A value without an offset is read in the site's `timezone`, or UTC without one.

**A page now expires at its `expiryDate`, not just after it.** This applies to `alloy build` and `alloy serve` too. An old page that expires at the moment its replacement publishes is no longer live with it for that one instant, so the two can share a URL.
