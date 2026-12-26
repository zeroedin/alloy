---
type: patch
---

Languages with the same `weight`, or none, now come in the same order in every build: the order of their codes. Before, the order was random, so a list of `page.translations` could change from one build to the next:

```yaml
languages:
  en:
  fr:
  de:
  es:
```

```liquid
{% for t in page.translations %}{{ t.lang }} {% endfor %}
```

On an English page, this now always gives `de es fr`. Before, it gave `fr de es`, `es fr de` or `de es fr`.

A different `weight` still comes first. If one of these languages has to be the default, give it the lowest `weight`.
