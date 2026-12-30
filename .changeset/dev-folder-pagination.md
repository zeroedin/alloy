---
type: patch
---

In `alloy dev`, pages that get their `pagination` from a `_data.yaml` now show every edit to their data file. Before, they showed only the first edit after a start.

For example, `content/shop/_data.yaml` makes a page of each product, and `content/shop/product.md` prints its price:

```yaml
pagination:
  data: site.data.products
  perPage: 1
  as: product
permalink: "/shop/{{ product.slug }}/"
```

After you changed a price in `data/products.yaml` from 8 to 9, and then to 10, `/shop/mug/` still showed 9. Now it shows 10.
