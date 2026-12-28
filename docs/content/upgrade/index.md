---
layout: doc
title: Upgrading Alloy
description: "How to upgrade Alloy to the latest version for each install method."
---

Upgrade instructions for each install method. Run `alloy version` after upgrading to confirm the new version.

## Homebrew

```bash
brew update && brew upgrade alloy-ssg
```

`brew update` refreshes tap metadata first. Third-party taps like `zeroedin/alloy-ssg` can go stale without it — `brew upgrade` may report "already installed" even when a new version is available.

## Go install

```bash
go install github.com/zeroedin/alloy@latest
```

## Binary download

Download the latest release for your platform from the [GitHub releases page](https://github.com/zeroedin/alloy/releases/latest) and replace the existing binary in your `PATH`.

## From source

```bash
git fetch origin
git switch main
git pull --ff-only origin main
go build -o alloy .
```

Move the built binary to your `PATH` if it is not already there.

## Verifying the upgrade

```bash
alloy version
```

## Record the new version

`alloy.lock` names the version of Alloy that built the site. It sits in the project root: next to your config file, or in the folder you pass with [`--root`](/cli/#--root-flag).

```yaml
# alloy.lock
alloy: 0.13.0
```

`alloy build` adds the file after a build that passes. Commit it, so a site isn't built with another version of Alloy by accident, on another computer or in CI.

When you have another version, older or newer, `alloy build`, `alloy dev` and `alloy serve` stop before they build. Your last output stays as it was:

```text
Error: This site was built with Alloy 0.13.0. You have 0.14.0.
To build it with 0.14.0, run again with --update-lock.
To use 0.13.0, see https://alloyssg.dev/upgrade/
```

After an upgrade, run any of the three with `--update-lock` and commit the change:

```bash
alloy build --update-lock
```

- **In CI:** if your workflow installs the latest Alloy, its builds stop when a new version comes out, until you commit an updated `alloy.lock`. To choose when you upgrade, install the version that `alloy.lock` names.
- **Pre-releases:** `0.14.0-rc1` and `0.14.0` are different versions.
- **Older versions:** Alloy 0.12.1 and earlier don't read `alloy.lock`, so they still build any site.

## Install an earlier version

To use the version that `alloy.lock` names, download it from the [list of releases](https://github.com/zeroedin/alloy/releases). Homebrew only installs the latest version.

## Breaking changes

Check the [release notes](/releases/) for breaking changes before upgrading.
