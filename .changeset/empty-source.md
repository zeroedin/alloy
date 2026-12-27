---
type: patch
---

A source with nothing after its name no longer crashes Alloy:

```yaml
sources:
  posts:
```

`alloy build` and `alloy serve` now stop with an error that says what's missing, as they do for `posts: {}`, and `alloy dev` shows it:

```
Error: source "posts": unknown type "": use rest, graphql or plugin
```

Before, all three stopped with `panic: runtime error: invalid memory address or nil pointer dereference`.
