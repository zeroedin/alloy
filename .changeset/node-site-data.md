---
type: minor
---

A Node plugin can now read the site's data as `alloy.data`, as a plugin without Node already could. It's the data templates read as `site.data`, after `onDataFetched`, in filters, shortcodes and hooks, and in every Node process Alloy runs the plugin in. In `alloy dev` it updates when a data file changes. Before, `alloy.data` was `undefined` in a Node plugin.

With `data/features.yaml` holding `flags: { beta: true }`, a page that prints `Beta: {{ "beta" | flag }}`, and this plugin:

```javascript
export const runtime = "node";
export default function (alloy) {
  alloy.filter("flag", (name) => (alloy.data.features.flags[name] ? "on" : "off"));
}
```

```text
# before: exit 1
Error: template rendering: liquid render error in index.md: filter "flag": node filter "flag": node error: Cannot read properties of undefined (reading 'features')

# now: exit 0, and the page prints
Beta: on
```

`alloy.data` is frozen at every level, so a plugin can't change what later pages read. It isn't set yet while the plugin's default export runs, so read it inside a filter, shortcode or hook. A data source runs before the site data exists, so it doesn't see `alloy.data` either.
