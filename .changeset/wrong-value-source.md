---
type: patch
---

A build error no longer names the wrong file for a value. When a template or a partial gives `page` another meaning, the error now says that Alloy couldn't trace the value, where it named the page's front matter before. For example, `page` in this partial is `site.data.other`, not the page:

```liquid
{% render 'card' with site.data.other as page, page: page %}
```

```text
  file:   layouts/card.liquid:1
  page:   content/post.md
  markup: {{ 10 | divided_by: page.n }}
  Alloy couldn't trace where the values on this line came from.
```

The same goes for:

- `{% increment page %}` and `{% decrement page %}`
- a partial used by two names, such as `card` and `./card`, with different values
- a loop over `page` with an `{% endfor %}` inside nested comments
- `{% include 'cards/page' %}`: Liquid sets a variable named after the partial, so `page` is empty there
- a key in brackets that Liquid works out from a text, such as `site.data.groups[page.key.first]`: it named the entry for the whole `page.key`

The error also names the right file in more cases: in a partial used only as `./card`, in one used as `{% render 'card' with page as page %}`, and for a value from `_data.yaml` when there's a folder named `_data.yml` next to it. For a value in a page's data, it no longer names an `onAfterValidation` hook that sets the same value: pages get their data before that hook runs.
