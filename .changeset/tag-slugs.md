---
type: patch
---

A site can now have two tags where one starts with the other, such as `java` and `javascript`, `go` and `golang`, or `CSS` and `CSS Grid`. Each tag gets its own page. Before, the build stopped with an error:

```text
Error: taxonomy "tags" has duplicate term slugs: [java]
```

The same goes for every other taxonomy. Two tags that would get the same page, such as `C++` and `C` (both `/tags/c/`), still stop the build.
