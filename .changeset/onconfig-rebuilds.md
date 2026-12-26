---
type: patch
---

An `onConfig` hook now starts from the site's own config on every rebuild in `alloy serve` and `alloy dev`. Before, it got the config it had already changed, so its changes added up. A plugin that adds a passthrough added it twice:

```javascript
// plugins/copy.js
export default function(alloy) {
  alloy.hook("onConfig", {}, (config) => {
    config.passthrough = [...(config.passthrough || []), { from: "vendor", to: "vendor" }];
    return config;
  });
}
```

`alloy serve` then stopped at the first edit, and `alloy dev` showed the same error after a plugin edit:

```text
Error: rebuild failed: output path conflict detected:
  vendor/v.txt is claimed by:
    1. passthrough "vendor" → "vendor"
    2. passthrough "vendor" → "vendor"
```

A change that an edited or deleted plugin no longer makes is now undone too, without a restart. For example, a folder it no longer adds leaves the site. If the plugin changes `build.output`, or stops setting it, the browser shows the site from the new folder.
