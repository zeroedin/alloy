---
type: minor
---

A new command, `alloy schema`, prints a [JSON Schema](https://json-schema.org/) for the config file or for front matter, for the version you have installed:

```sh
alloy schema config
alloy schema front-matter
```

Code editors use a schema to complete keys, show what each one does, and flag mistakes before you build. With the config schema, VS Code's YAML extension says this about a misspelled `plugins.timout`:

```text
Property timout is not allowed.
```

Each release also has both schemas online, at `https://alloyssg.dev/schema/v<version>/config.json` and `front-matter.json`. To use one, name it in the config file. In `alloy.config.yaml`, that's the first line:

```yaml
# yaml-language-server: $schema=https://alloyssg.dev/schema/v0.13.0/config.json
```

In `alloy.config.toml`, with the Taplo extension:

```toml
#:schema https://alloyssg.dev/schema/v0.13.0/config.json
```

In `alloy.config.json`, it's a key that Alloy ignores:

```json
"$schema": "https://alloyssg.dev/schema/v0.13.0/config.json"
```

- The config schema has every key, with its type, a description, and its default if it has one. It flags keys that Alloy doesn't know, and marks experimental ones with `x-alloy-experimental`.
- The front matter schema describes the built-in fields. Your own fields are always allowed.

Builds don't use the schemas, so a site that builds today still does.
