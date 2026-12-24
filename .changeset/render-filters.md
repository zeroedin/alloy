---
type: minor
---

A filter that Alloy doesn't know now fails the build in a partial used with `{% render %}` too, as it already did in layouts, in content, and in partials used with `{% include %}`. Before, the build passed, and the page showed the value without the filter.

`layouts/partials/card.liquid`, with a typo in `upcase`:

```liquid
<h2>{{ title | upcse }}</h2>
```

A layout with `{% render "partials/card", title: page.title %}` used to print `<h2>Hello</h2>`. Now the build stops:

```text
Error: rendering layout /site/layouts/default.liquid: liquid render error in /site/layouts/default.liquid: Liquid error: undefined filter upcse
  file:   layouts/partials/card.liquid:1
  page:   content/index.md
  markup: <h2>{{ title | upcse }}</h2>
```

Every other filter error in a rendered partial, such as a division by zero, now names the line in the partial too, not only the file.

**Migration:** a build that passed with an unknown filter in a rendered partial now fails. Correct the filter's name, or remove the filter if the page is right without it. If the filter comes from a plugin, check that the plugin is in the `plugins` folder and that it registers the filter under that name.
