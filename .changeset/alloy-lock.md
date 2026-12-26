---
type: minor
---

`alloy build` now records the version of Alloy that built your site, in a new file next to the config file, `alloy.lock`:

```yaml
alloy: 0.13.0
```

Your next build adds the file. Commit it, so a site isn't built with another version of Alloy by accident, on another computer or in CI. When the versions differ, older or newer, `alloy build`, `alloy dev` and `alloy serve` now stop before they build, and your last output stays as it was:

```
$ alloy build
Error: This site was built with Alloy 0.13.0. You have 0.14.0.
To build it with 0.14.0, run again with --update-lock.
To use 0.13.0, see https://alloyssg.dev/upgrade/
```

After you upgrade Alloy, run one of them with `--update-lock` and commit the change:

```sh
alloy build --update-lock
```

- **In CI:** if your workflow installs the latest Alloy, its builds stop when a new version comes out, until you commit an updated `alloy.lock`. To choose when you upgrade, install the version that `alloy.lock` names.
- **Pre-releases:** `0.14.0-rc1` and `0.14.0` are different versions.
- **Older versions:** Alloy 0.12.1 and earlier don't read `alloy.lock`, so they still build any site.
