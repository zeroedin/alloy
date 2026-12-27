---
type: patch
---

With `perPage: 1`, a `permalink` can now come from the item alone. Before, this stopped the build:

```yaml
pagination:
  data: site.data.products
  perPage: 1
  as: product
permalink: "{{ product.url }}"
```

Products with the URLs `/shoes/` and `/hats/red/` now get their pages at `/shoes/` and `/hats/red/`. A product without one stops the build:

```
Error: pagination for products.md: item 3: template permalink "{{ product.url }}" rendered to empty string for products.md
  file:   content/products.md
  page:   content/products.md
```

- **A plugin's filter** in such a `permalink` now only gets the items' values. Before, it also got an empty one, which could stop the build.
- **The source page,** `products.md` here, has no URL of its own anymore: `url` is empty where a collection or a tag lists it. Before, it was one that didn't exist, such as `/shop//` for `/shop/{{ product.slug }}/`.
