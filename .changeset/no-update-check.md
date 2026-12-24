---
type: minor
---

A new flag, `--no-update-check`, turns off the update check for one run, whatever `updateCheck` says in the config. Use it where a request to GitHub at startup isn't wanted, or where you can't edit the site's config: hosted previews, CI, and scripts that start `alloy dev` or `alloy serve`.

With `updateCheck: true` in `alloy.config.yaml`:

```
$ alloy dev
Serving at http://localhost:3000
Update available: 0.11.0 → v0.12.1 — https://alloyproject.org/docs/upgrade/

$ alloy dev --no-update-check
Serving at http://localhost:3000
```

With the flag, Alloy makes no request to GitHub and doesn't read or write its update cache. Every command takes the flag, so a script can pass it to any of them, but only `alloy dev` and `alloy serve` have a check for it to turn off. `alloy version --check` still checks, and the config is still the only way to turn the check on.
