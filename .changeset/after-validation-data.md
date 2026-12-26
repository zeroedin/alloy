---
type: patch
---

`alloy dev` now runs `onAfterValidation` again after a data file changes, as a full build does. Before, what the hook had added to `site.data` was gone until the next full rebuild. With this plugin:

```js
export default function (alloy) {
  alloy.hook("onAfterValidation", {}, ({ cascade }) => ({
    cascade: { stamp: { v: "S " + cascade.team.name } },
  }));
}
```

`{{ site.data.stamp.v }}` is `S one` when `data/team.yaml` has `name: one`, and `S two` on the next page built after you change it to `name: two`. Before, it was empty then.

- **Only templates get the hook's changes in `alloy dev` now,** as in a full build. Before, `page` values, pagination and `alloy.data` got them too, until a data file changed. So an item that the hook added to a paginated list got a page in `alloy dev` that `alloy build` didn't make.
- **If you delete the data folder,** `onDataFetched` and `onAfterValidation` run on the data that's left.
