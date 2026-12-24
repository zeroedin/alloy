---
type: patch
---

A language with no settings no longer crashes the build. `fr:` with nothing after it now means the same as `fr: {}`:

```yaml
languages:
  en:
    root: true
  fr:
```

The French pages are built under `/fr/`, with the site's title.
