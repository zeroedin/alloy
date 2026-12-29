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

Alloy's Liquid library is also updated, to liquidgo v5.14.8. This fixes `{% when %}` with three or more values: when the second one was in quotes, the ones after it were ignored. For a page with `kind: help`, this printed `other` and now prints `book`:

```liquid
{% case page.kind %}
  {% when "docs", "guide", "help" %}book
  {% else %}other
{% endcase %}
```

If a template has a second `{% when %}` for a value that was ignored, such as `{% when "help" %}` here, both now match and both are printed. Keep that value only in the `{% when %}` that should print, and take it out of the other.
