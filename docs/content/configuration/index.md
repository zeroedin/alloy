---
layout: doc
title: Configuration
nav_weight: 15
description: "All alloy.config.yaml options with types, defaults, and examples."
---

Alloy reads its configuration from `alloy.config.yaml` (also `.yml`, `.toml`, or `.json`) in the project root. The first match wins.

```yaml
# alloy.config.yaml
title: "My Site"
baseURL: "https://example.com"
language: "en"
```

Both `title` and `baseURL` are required. Other fields default to sensible values when omitted.

## Check the config in your editor

With the config's [JSON Schema](/cli/#alloy-schema), an editor can complete keys, show what each one does, and flag mistakes before you build. Name the schema in the config file, with your version of Alloy in the URL.

In `alloy.config.yaml`, with an editor that uses the YAML language server, such as VS Code with the YAML extension:

```yaml
# yaml-language-server: $schema=https://alloyssg.dev/schema/v0.13.0/config.json
title: "My Site"
baseURL: "https://example.com"
```

In `alloy.config.toml`, with Taplo:

```toml
#:schema https://alloyssg.dev/schema/v0.13.0/config.json
title = "My Site"
baseURL = "https://example.com"
```

In `alloy.config.json`:

```json
{
  "$schema": "https://alloyssg.dev/schema/v0.13.0/config.json",
  "title": "My Site",
  "baseURL": "https://example.com"
}
```

Alloy ignores all three. To use a file instead of the URL, save the schema with `alloy schema config > alloy.config.schema.json` and name it as `./alloy.config.schema.json`.

## Top-level fields

| Field | Type | Default | Description |
|---|---|---|---|
| `title` | string | — (required) | Site title. Available in templates as `site.title`. |
| `baseURL` | string | — (required) | Full URL including protocol. Used by the `url` and `absolute_url` filters and sitemap generation. [`--base-url`](/cli/#--base-url-flag) overrides it for one run. |
| `language` | string | `"en"` | Default site language code. Available as `site.language`. |
| `timezone` | string | — | The site's time zone, as an IANA name such as `America/Los_Angeles`. See below. |
| `updateCheck` | boolean | `false` | Check for newer Alloy versions when `alloy dev` or `alloy serve` starts. See below. |

### `timezone`

Sets the time zone Alloy reads and shows dates in:

```yaml
timezone: America/Los_Angeles
```

- **Reading:** a date without an offset, such as `2026-05-01` or `2026-05-01 09:00:00`, means that time in the site's zone. That holds for front matter, data files, `_data.yaml`, and a date string given to the `date` filter. A date with an offset, such as `2026-05-02T05:00:00Z`, keeps its exact moment.
- **Showing:** every date is shown in the site's zone: the [`date` filter](/templates/filters/#date-filter), `"now"`, and the `:year`, `:month` and `:day` [permalink tokens](/content/permalinks/).

For a page that shows `{{ page.date | date: "%B %-d, %Y %H:%M %Z" }}`:

| Front matter | Without `timezone` | With `timezone: America/Los_Angeles` |
|---|---|---|
| `date: 2026-05-01` | May 1, 2026 00:00 UTC | May 1, 2026 00:00 PDT |
| `date: 2026-05-02T05:00:00Z` | May 2, 2026 05:00 UTC | May 1, 2026 22:00 PDT |

Without `timezone`:

- A date without an offset is UTC. The exception is a TOML date without quotes, such as `date = 2026-05-01`: it gets the offset the build machine has at the time of the build.
- A date with an offset is shown with that offset.
- `"now"` has the build machine's offset too.

So the same site can build differently on two machines, or before and after a clock change. Set `timezone`, even to `UTC`, to get the same dates everywhere.

If you add `timezone` to an existing site, its dates without an offset move to the new zone, and its dates with one are shown in it. A `publishDate` or `expiryDate` without an offset then takes effect at that time in your zone. A date near midnight can move to another day, on the page and in a URL built from `:year`, `:month` and `:day`.

An unknown zone fails the build:

```text
Error: validation error: timezone: unknown time zone "America/Las_Angeles"
```

### `updateCheck`

When `true`, Alloy checks GitHub Releases for a newer version each time `alloy dev` or `alloy serve` starts. The check runs in the background without blocking server startup. `alloy build` never checks.

Alloy caches the result at `~/.config/alloy/update-check.json` (respects `XDG_CONFIG_HOME`) for 24 hours. Within that window, Alloy reads the cache instead of making a network request. Running `alloy version --check` queries GitHub immediately and overwrites the cache, resetting the 24-hour TTL.

To turn the check off for one run without editing the config, pass [`--no-update-check`](/cli/#passive-update-notifications).

```yaml
updateCheck: true
```

## `build`

Controls output directory and cleanup behavior.

```yaml
build:
  output: "_site"
  clean: true
```

| Field | Type | Default | Description |
|---|---|---|---|
| `build.output` | string | `"_site"` | Output directory for the built site. Must be inside the project root, and not the root itself. |
| `build.clean` | boolean | `true` | Delete the output directory before each build. Set `false` to preserve files from previous builds. |

`build.output` is checked after it's resolved, so `"../../elsewhere"` fails, and so do `"."` and `"sub/.."`, which would make the clean delete your project:

```text
Error: validation error: build.output: path "../../elsewhere" writes outside the project root
Error: validation error: build.output: path "." resolves to the project root, which the output clean would delete
```

It can't be one of the site's source folders either, such as `content` or `static`, since a build empties the output directory first:

```text
Error: output directory "content" conflicts with managed directory "content"
```

The clean runs after Alloy checks the build: output path conflicts, aliases and permalinks, and `onAfterValidation` hooks. A build that fails those checks leaves your previous output in place. A build that fails while rendering, such as a missing layout or a filter that throws, fails after the clean, so the output directory is left empty.

## `content`

Controls which files are treated as content and how Markdown is rendered.

```yaml
content:
  formats: ["md", "html"]
  markdown:
    toc: true
    goldmark:
      unsafe: true
      typographer: false
      templateTags: true
      autoHeadingID: true
      customElements: true
```

| Field | Type | Default | Description |
|---|---|---|---|
| `content.formats` | string[] | `["md", "html"]` | File extensions treated as content pages. Other files in `content/` are copied as passthrough. |
| `content.markdown.toc` | boolean | `true` | Generate `page.toc` heading structure for Markdown pages. Set `false` to disable. |
| `content.markdown.goldmark.unsafe` | boolean | `true` | Allow raw HTML in Markdown. Set `false` to leave it out of the page. |
| `content.markdown.goldmark.typographer` | boolean | `false` | Convert straight quotes to smart quotes, `--` to en-dash, `---` to em-dash. |
| `content.markdown.goldmark.templateTags` | boolean | `true` | Treat `{{ }}` and `{% %}` in Markdown prose as template syntax. Set `false` to render them as literal text. |
| `content.markdown.goldmark.autoHeadingID` | boolean | `true` | Add `id` attributes to headings. Also activates `{.class #id key=value}` block-level attribute syntax. |
| `content.markdown.goldmark.customElements` | boolean | `true` | Treat multi-line custom elements (tags with hyphens) as block-level HTML. Preserves content inside verbatim. |

## `structure`

Override default directory names. All paths are relative to the project root.

```yaml
structure:
  content: "content"
  layouts: "layouts"
  assets: "assets"
  static: "static"
  data: "data"
  plugins: "plugins"
  components: "components"
```

| Field | Type | Default | Description |
|---|---|---|---|
| `structure.content` | string | `"content"` | Content files directory. |
| `structure.layouts` | string | `"layouts"` | Template layouts directory. |
| `structure.assets` | string | `"assets"` | Processed assets directory. |
| `structure.static` | string | `"static"` | Static files directory (copied verbatim to output root). |
| `structure.data` | string | `"data"` | Global data files directory. |
| `structure.plugins` | string | `"plugins"` | Plugin files directory. |
| `structure.components` | string | `"components"` | SSR component source directory. Watched during `alloy serve` for re-rendering. Experimental -- see [SSR](/experimental/ssr/). |

## `plugins`

```yaml
plugins:
  timeout: 5000
  workers: "auto"
```

| Field | Type | Default | Description |
|---|---|---|---|
| `plugins.timeout` | integer | `5000` | Hook timeout in milliseconds. Alloy discards a timed-out hook's mutations. |
| `plugins.workers` | integer or `"auto"` | `"auto"` | Node subprocess worker count for per-page hooks. `"auto"` uses `min(CPU_count / 2, 8)` with a floor of 2. |

## `taxonomies`

Declare which front matter keys create taxonomy collections. Each key can be a bare declaration or an object with options.

```yaml
taxonomies:
  tags:
  categories:
    permalink: "/sections/:slug/"
    layout: "term"
    render: false
```

| Field | Type | Default | Description |
|---|---|---|---|
| `taxonomies.<name>.permalink` | string | `"/<name>/:slug/"` | URL pattern for term pages. |
| `taxonomies.<name>.layout` | string | taxonomy name | Layout template for index and term pages. |
| `taxonomies.<name>.render` | boolean | `true` | Generate output pages. Set `false` for data-only taxonomies. |

See [Taxonomies](/collections/taxonomies/) for usage.

## `collections`

Declare sections as collections without date-based permalink patterns.

```yaml
collections:
  releases:
    sortBy: "date"
    order: "desc"
```

| Field | Type | Default | Description |
|---|---|---|---|
| `collections.<name>.sortBy` | string | `"date"` | Front matter field to sort by. |
| `collections.<name>.order` | string | `"desc"` | Sort direction. `"asc"` or `"desc"`. |

See [Collections](/collections/) for usage.

## `pagination`

```yaml
pagination:
  path: "page"
```

| Field | Type | Default | Description |
|---|---|---|---|
| `pagination.path` | string | `"page"` | URL segment for paginated pages (e.g., `/articles/page/2/`). |

See [Pagination](/content/pagination/) for usage.

## `data`

Map external files into the `site.data.*` namespace.

```yaml
data:
  files:
    tokens: "node_modules/@rhds/tokens/json/rhds.tokens.json"
    cem: "../custom-elements.json"
```

| Field | Type | Default | Description |
|---|---|---|---|
| `data.files.<key>` | string | — | Path to an external data file (YAML, JSON, or TOML). Relative to project root. Available as `site.data.<key>`. |

See [Data Files](/content/data-files/) for formats and external sources.

## `sources`

Fetch data from REST APIs, GraphQL endpoints, or plugin handlers at build time.

```yaml
sources:
  posts:
    type: "rest"
    url: "https://api.example.com/posts.json"
    cache: 3600
    as: "posts"

  products:
    type: "graphql"
    endpoint: "https://api.example.com/graphql"
    query: |
      { products { id, name, price } }
    cache: 1800
    as: "products"

  blog:
    type: "plugin"
    plugin: "cms-posts"
    cache: 3600
    as: "blog"
```

| Field | Type | Default | Description |
|---|---|---|---|
| `sources.<name>.type` | string | — | `"rest"`, `"graphql"`, or `"plugin"`. Any other value fails the build. |
| `sources.<name>.url` | string | — | Endpoint URL (rest). |
| `sources.<name>.endpoint` | string | — | GraphQL endpoint URL. |
| `sources.<name>.query` | string | — | GraphQL query string. |
| `sources.<name>.headers` | map | — | [Request headers](/content/data-files/#request-headers) (rest and graphql). `${NAME}` in a value reads an environment variable. |
| `sources.<name>.plugin` | string | — | Plugin source handler name (for `type: "plugin"`). [Node plugins](/plugins/node/#data-source-plugins) only. |
| `sources.<name>.cache` | integer | — | How many seconds to reuse the fetched data, saved in `.alloy/fetch-cache/`. Without it, the source is fetched on every build. |
| `sources.<name>.as` | string | source key | `site.data.*` key for the fetched data. Defaults to the source map key. |

A source that can't be fetched [fails the build](/content/data-files/#when-a-source-fails). See [Data Files — External data sources](/content/data-files/#external-data-sources) for usage.

## `passthrough`

Copy external directories or glob patterns into the output.

```yaml
passthrough:
  - from: "../design-system/dist/elements"
    to: "elements"
  - from: "fonts/**/*.woff2"
    to: "assets/fonts"
    exclude:
      - "*.map"
```

| Field | Type | Default | Description |
|---|---|---|---|
| `passthrough[].from` | string | — (required) | Source path or glob pattern. Relative to project root. |
| `passthrough[].to` | string | — | Destination path in the output directory. `"."` targets the output root. Must stay inside the output directory: see [Passthrough Copy](/assets/passthrough/). |
| `passthrough[].exclude` | string[] | — | Glob patterns to skip. |

## `watch`

Register external directories for file watching during `alloy dev` and `alloy serve`. Changes trigger the appropriate pipeline stage.

```yaml
watch:
  - from: "../design-system/elements"
    type: "content"
  - from: "../shared-layouts"
    type: "layout"
```

| Field | Type | Default | Description |
|---|---|---|---|
| `watch[].from` | string | — | Directory to watch. Cannot overlap `structure.*` directories. |
| `watch[].type` | string | — | Pipeline stage to trigger: `"content"`, `"layout"`, or `"data"`. |

The folder has to be there when `alloy dev` or `alloy serve` starts. The site's own folders, such as `static/` and `data/`, are used as soon as you create them.

## `sitemap`

Alloy generates `sitemap.xml` by default. Disable it or set global defaults.

```yaml
sitemap:
  changefreq: "weekly"
  priority: 0.5
```

Disable sitemap generation entirely:

```yaml
sitemap: false
```

| Field | Type | Default | Description |
|---|---|---|---|
| `sitemap` | boolean or object | `true` | Set `false` to disable sitemap generation. |
| `sitemap.changefreq` | string | — | Default `<changefreq>` for all pages. |
| `sitemap.priority` | float | — | Default `<priority>` for all pages (0.0–1.0). |

Per-page overrides in front matter: `sitemap: { priority: 1.0 }` or `sitemap: false` to exclude a page.

## `links`

Settings for the [check for broken links](/cli/#broken-links) within the site.

```yaml
links:
  ignore: ["/api/", "/media/"]
  failOnBroken: true
```

| Field | Type | Default | Description |
|---|---|---|---|
| `links.ignore` | string[] | — | The start of paths that aren't checked, such as those the host serves itself. Each starts with `/`, and leaves out the path of a `baseURL` such as `https://example.com/docs`. |
| `links.failOnBroken` | boolean | `false` | Makes a broken link fail `alloy build` and `alloy serve`. For a single build, use [`alloy build --fail-on-broken-links`](/cli/#broken-links). |

## `languages`

Opt-in multilingual support. Each key is a language code with its own content tree under `content/<code>/`.

```yaml
languages:
  en:
    title: "My Site"
    weight: 1
    root: true
    strings:
      read_more: "Read more"
  fr:
    title: "Mon Site"
    weight: 2
    strings:
      read_more: "Lire la suite"
```

| Field | Type | Default | Description |
|---|---|---|---|
| `languages.<code>.title` | string | — | Language-specific site title. Overrides top-level `title`. |
| `languages.<code>.weight` | integer | — | Sort order. Lowest weight is the default language. Without one, a language counts as 0. Languages with the same weight come in the order of their codes. |
| `languages.<code>.root` | boolean | `false` | Output at site root (`_site/`) instead of `_site/<code>/`. |
| `languages.<code>.strings` | map | — | Translation strings for shared layouts. Access via `site.language.strings.<key>`. |

See [Internationalization](/advanced/i18n/) for content structure and template usage.

## `ssr`

Experimental server-side rendering. See [SSR](/experimental/ssr/) for details.

```yaml
ssr:
  command: "node ssr-worker.mjs"
  mode: "exec"
  timeout: "10s"
```

| Field | Type | Default | Description |
|---|---|---|---|
| `ssr.command` | string | — | Command that reads what's inside a page's `<body>` and writes it back rendered. |
| `ssr.mode` | string | `"exec"` | `"exec"` starts the command for each page. `"stream"` starts it once and sends it one page at a time, and starts it again if a page fails. |
| `ssr.timeout` | string | `"30s"` | How long a page can take, with a unit, such as `"10s"` or `"500ms"`. |

## Full example

```yaml
title: "My Site"
baseURL: "https://example.com"
language: "en"
timezone: "America/Los_Angeles"
updateCheck: true

build:
  output: "_site"
  clean: true

content:
  formats: ["md", "html"]
  markdown:
    toc: true
    goldmark:
      unsafe: true
      typographer: true
      templateTags: true
      autoHeadingID: true
      customElements: true

structure:
  content: "content"
  layouts: "layouts"

plugins:
  timeout: 5000
  workers: "auto"

taxonomies:
  tags:
  categories:

pagination:
  path: "page"

sitemap:
  changefreq: "weekly"
  priority: 0.5

passthrough:
  - from: "node_modules/@rhds/elements/elements"
    to: "assets/elements"
    exclude: ["*.map", "demo/"]

sources:
  team:
    type: "rest"
    url: "https://api.example.com/team.json"
    cache: 3600
    as: "team"
```
