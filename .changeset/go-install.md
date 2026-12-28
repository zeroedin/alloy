---
type: patch
---

`go install` works again:

```sh
go install github.com/zeroedin/alloy@latest
```

Before, it stopped with an error, and no `alloy` was installed:

```
The go.mod file for the module providing named packages contains one or
more replace directives. It must not contain directives that would cause
it to be interpreted differently than if it were the main module.
```

Alloy's Liquid library is also updated, to liquidgo v5.14.8. Your templates need no changes.
