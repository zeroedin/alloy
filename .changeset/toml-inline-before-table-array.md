---
type: patch
---

Inline tables in a TOML array now keep their own key order when a later element of an array of tables writes `[[table]]`s at the same path. Before, every inline table there came out in the first one's order.

With `data/t.toml` holding:

```toml
[[rev]]
x = [{b = 1, a = 2}, {a = 3, b = 4}]

[[rev]]
[[rev.x]]
z = 1
a = 2
```

`{{ site.data.t.rev | json }}` gives:

| | `rev` |
|---|---|
| Before | `[{"x":[{"b":1,"a":2},{"b":4,"a":3}]},{"x":[{"z":1,"a":2}]}]` |
| Now | `[{"x":[{"b":1,"a":2},{"a":3,"b":4}]},{"x":[{"z":1,"a":2}]}]` |
