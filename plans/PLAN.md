# Alloy — Static Site Generator Specification

## Context

Alloy is a new static site generator that combines Hugo's raw speed with 11ty's extensibility. The name reflects the idea: an alloy of two great tools into something stronger than either.

**Problem**: Hugo is blazing fast but rigid — Go templates are unfriendly and extensibility requires rebuilding the binary. 11ty is beautifully extensible but JavaScript-based, making it slow for large sites. No SSG today offers both fast builds for thousands of pages AND a rich plugin ecosystem.

**Goal**: Build a Go-based SSG that compiles thousands of pages in seconds, uses Liquid templates for familiar DX, and supports a Node.js plugin bridge for extensibility — without sacrificing performance.

---

## Core Architecture

```
┌─────────────────────────────────────────────────┐
│                   Alloy CLI                      │
│              (single Go binary)                  │
├─────────────────────────────────────────────────┤
│  Config Loader → Content Discovery → Data Cascade│
│       ↓               ↓                ↓         │
│  Front Matter    File Watcher     Global Data    │
│  Extraction      (dev mode)       Merge          │
├─────────────────────────────────────────────────┤
│              Build Pipeline                      │
│  ┌─────┐  ┌──────┐  ┌────────┐  ┌───────────┐  │
│  │Parse│→ │Transform│→│Template│→ │Write Output│ │
│  │Content│ │(plugins)│ │Render │  │   Files   │  │
│  └─────┘  └──────┘  └────────┘  └───────────┘  │
├─────────────────────────────────────────────────┤
│  Template Engine          │  Assets              │
│  (Notifuse/liquidgo)      │  (copy, plugin hooks) │
├───────────────────────────┤──────────────────────┤
│          Node Bridge (opt-in, IPC)               │
│     Event hooks for JS/TS plugin execution       │
└─────────────────────────────────────────────────┘
```

### Language & Runtime
- **Core**: Go (single binary, no runtime deps). Use the latest stable Go version, provided all dependencies are compatible.
- **Template engine**: Notifuse/liquidgo (Liquid syntax, MIT, zero deps, parse-once/render-many)
- **Node bridge**: Opt-in. Only spawned if the project has JS/TS plugins. Communicates via IPC (length-prefixed JSON-RPC over stdin/stdout).

---

## 1. Project Structure

A user's Alloy project:

```
my-site/
├── alloy.config.yaml          # Site config (YAML, TOML, or JSON)
├── content/                   # Content files (Markdown, HTML, txt)
│   ├── index.md               # Site root page → /
│   ├── about.html             # Standalone page → /about/
│   └── blog/
│       ├── _data.yaml         # Directory-level data (cascades down)
│       ├── index.md           # Blog landing page → /blog/
│       ├── first-post.md      # Blog post → /blog/first-post/
│       └── second-post/       # Page bundle (co-located assets)
│           ├── index.md       # → /blog/second-post/
│           └── hero.jpg
├── layouts/                   # Template files (Liquid)
│   ├── default.liquid         # Fallback layout for all pages
│   ├── blog.liquid            # Blog index layout (matches section name)
│   ├── post.liquid            # Blog post layout (child of date-based section)
│   └── partials/              # Reusable template fragments
│       ├── header.liquid
│       └── footer.liquid
├── assets/                    # Processed assets (CSS, JS, images)
│   ├── css/
│   ├── js/
│   └── img/
├── static/                    # Copied as-is to output
├── data/                      # Global data files (YAML, JSON, CSV)
│   ├── navigation.yaml        # → site.data.navigation
│   └── nav/                   # Subdirectories create nested namespaces
│       ├── main.yaml          # → site.data.nav.main
│       └── footer.json        # → site.data.nav.footer
└── plugins/                   # Plugins (opt-in)
    ├── word-count.js          # JS plugin — runs on embedded QuickJS (Tier 2)
    ├── custom-slugify.wasm    # WASM plugin — compiled from Rust/AS/Go (Tier 2)
    └── css-minifier.js        # Node plugin — exports runtime: "node" (Tier 3)
```

### Config File (`alloy.config.yaml`)
```yaml
title: "My Site"
baseURL: "https://example.com"
language: "en"
timezone: "America/Los_Angeles"   # Zone for dates (issue #1553)

build:
  output: "_site"              # Output directory
  clean: true                  # Clean output before build

content:
  formats: ["md", "html"]     # Enabled content formats (default)
  markdown:
    goldmark:                  # Goldmark options
      unsafe: true             # Required: pass through raw HTML blocks
      typographer: true
      templateTags: true       # Auto-detect and preserve {{ }}/{% %} in Markdown (default: true)
      customElements: true     # Treat custom elements (tags with hyphens) as block-level HTML (default: true)

plugins:
  node: true                   # Enable Node bridge
  timeout: 5000                # Plugin timeout (ms)

updateCheck: true                 # Opt-in passive update notification (default: false)

structure:                       # Override default directory paths (all relative to project root)
  content: "content"             # Default: "content"
  layouts: "layouts"             # Default: "layouts"
  assets: "assets"               # Default: "assets"
  static: "static"               # Default: "static"
  data: "data"                   # Default: "data"
  plugins: "plugins"             # Default: "plugins"
  components: "components"       # Default: "components" (SSR component source directory)

taxonomies:
  tags:                          # auto-generates /tags/ and /tags/:slug/
  categories:                    # auto-generates /categories/ and /categories/:slug/

pagination:
  path: "page"                 # Paginated URL segment (default: "page" → /blog/page/2/)

passthrough:
  - from: "../design-system/dist/elements"
    to: "elements"
  - from: "../shared-assets/fonts"
    to: "assets/fonts"
```

### Custom Directory Structure

The default project structure uses `content/`, `layouts/`, `assets/`, `static/`, `data/`, and `plugins/` at the project root. When SSR is configured, `components/` is also used (configurable via `structure.components`). The `structure:` config overrides these paths for projects with non-standard layouts:

```yaml
# alloy.config.yaml — monorepo example
structure:
  content: "./docs/pages/"
  layouts: "./docs/layouts/"
  assets: "./docs/assets/"
  static: "./docs/static/"
  data: "./data/"
  plugins: "./tools/plugins/"

passthrough:
  - from: "./elements/dist/"
    to: "assets/packages/elements"
```

For a project structured like:

```
my-monorepo/
├── alloy.config.yaml
├── data/
│   └── navigation.yaml
├── docs/
│   ├── pages/              ← content
│   ├── layouts/            ← layouts
│   ├── assets/             ← assets
│   └── static/             ← static
└── elements/
    ├── dist/               ← passthrough to output
    └── src/
```

All `structure:` paths are relative to the project root. When omitted, each directory defaults to its standard name (`content`, `layouts`, etc.). The pipeline, file watcher, and dev server all use the configured paths — no other changes needed.

### Supported Data Formats

Alloy supports YAML, TOML, and JSON wherever structured data is accepted:

**Config file** — detected by file extension:
- `alloy.config.yaml` or `alloy.config.yml`
- `alloy.config.toml`
- `alloy.config.json`

**Front matter** — detected by delimiter:

| Delimiter | Format | Example |
|---|---|---|
| `---` | YAML | `---`<br>`title: "My Post"`<br>`---` |
| `+++` | TOML | `+++`<br>`title = "My Post"`<br>`+++` |
| `{` | JSON | `{ "title": "My Post" }` |

**Front matter is required on content files only.** Files in the content directory whose extension matches `content.formats` (default: `["md", "html"]`) are content files — front matter delimiters are required. Empty front matter (`---\n---`) is valid (all fields default to nil/zero), but no delimiters at all is not. This avoids the edge-case bugs Hugo encounters with frontmatter-less files and ensures every page has an explicit metadata boundary. The error message should suggest adding empty front matter if the author has no metadata to set. Layouts, partials, data files, and other non-content files do not have or require front matter — they are templates and structured data, not content pages.

**Content-colocated passthrough** — Files in the content directory whose extension does NOT match `content.formats` are automatically copied to the output directory preserving their path relative to `content/`. No front matter check, no template processing, no Markdown rendering — raw file copy. This enables colocation of assets with content:

```
content/about/
├── index.md              ← content file (processed through pipeline)
├── diagram.svg           ← passthrough (copied to _site/about/diagram.svg)
├── hero.png              ← passthrough (copied to _site/about/hero.png)
├── page.html             ← has front matter → content file (processed)
├── standalone.html       ← NO front matter + <!DOCTYPE> → passthrough (full doc)
└── fragment.html         ← NO front matter + no DOCTYPE → content (fragment, wrapped by cascade layout)
```

**HTML front matter detection** — `.html` files matching `content.formats` are classified based on their content:

1. **Has front matter** (`---`, `+++`, `{`) → content page, processed normally
2. **No front matter + full HTML document** (starts with `<!DOCTYPE` or `<html>`) → passthrough, copied to output as-is
3. **No front matter + HTML fragment** (no DOCTYPE, no `<html>`) → content page with empty front matter. The file body is the page content, rendered into the cascade layout via `{{ content }}`. All metadata (layout, tags, etc.) comes from the `_data.yaml` cascade. **Note:** HTML fragments go through template processing — Liquid tags ARE evaluated.

**`.liquid` content files** — `content.formats` controls which extensions are eligible to be content:

- `liquid` in `content.formats` → `.liquid` files processed as content
- `.liquid` is NOT in the default `content.formats` list — with default settings, `.liquid` files in `content/` are passthrough

Fragments inherit layout from the cascade chain: `_data.yaml` `layout:` → default layout fallback (`default.liquid`, then `default.html`). A `_data.yaml` with `layout: element` wraps every fragment in that directory with the element layout, producing full HTML documents in the output. `layout: false` in `_data.yaml` skips layout wrapping — the fragment passes through unwrapped.

```
content/patterns/card/
├── _data.yaml           ← layout: "element"
├── index.html           ← has front matter → content page
└── patterns/
    ├── themes.html      ← fragment → wrapped in element layout
    └── image.html       ← fragment → wrapped in element layout
```

`.md` files always require front matter — they are always content. A markdown file without front matter delimiters is a build error.

During content discovery, `DiscoverWithPassthrough` collects two lists: content pages (matching formats) and passthrough files (everything else). Excluded from passthrough: `_data.yaml`/`_data.yml` (cascade data), dot-prefixed files (`.DS_Store`, `.gitkeep`, etc.), and directories. The pipeline copies passthrough files to the output directory during Phase 3 (output writing), alongside static and passthrough-config files. All modes (dev, serve, build) write to `_site/` and serve from there.

**Data files** (`data/`, `_data.*`) — detected by file extension:
- `.yaml`, `.yml`
- `.toml`
- `.json`
- `.csv` (parsed as array of maps, header row = keys)

All formats parse into `map[string]any` — the rest of the pipeline (data cascade, template context, plugin hooks) is format-agnostic.

**Subdirectories create nested namespaces (issue #983).** `LoadDirectory` recurses into subdirectories. Each subdirectory becomes a nested map key, and files within it are keyed by stem name within that namespace:

```text
data/
├── navigation.yaml          → site.data.navigation
├── nav/
│   ├── main.yaml            → site.data.nav.main
│   └── footer.json          → site.data.nav.footer
└── api/
    └── v2/
        └── endpoints.toml   → site.data.api.v2.endpoints
```

Nesting depth is unlimited. Root-level files and subdirectory namespaces coexist in the same result map. Empty subdirectories (containing no data files at any depth) produce no key — they are silently skipped.

**Data file name collisions are build errors.** Data files are keyed by stem name (filename without extension), so `team.csv` and `team.yaml` both claim the key `"team"`. If two or more data files in the same directory share a stem name, the build fails:

```
[alloy] ERROR Data file conflict in data/:
        "team" is claimed by:
          1. team.csv
          2. team.yaml
        Resolve by renaming one file.
        Build aborted.
```

This follows the same principle as output path conflicts (§2): no silent overwrites, no priority system. The user must resolve collisions explicitly. Stem collision detection applies recursively within subdirectories — `data/sub/team.yaml` and `data/sub/team.json` is also a collision.

**Malformed data files are build errors (issue #982).** If any data file in the data directory fails to parse (invalid YAML, malformed JSON, broken TOML, unreadable CSV), the build fails with an error naming the file. No partial loading — a single bad file aborts the entire build rather than silently dropping the data directory's contents.

**All data directory errors are fatal (issue #982).** `loadSiteData` must propagate errors from `data.LoadDirectory` — stem collisions, parse errors, and I/O errors all abort the build. The only exception is `fs.ErrNotExist` (data directory does not exist), which is silently ignored since not every project uses data files. This matches the external data files path, where file-not-found and parse errors are already fatal. A non-existent data directory is valid; a data directory with broken files is not.

**Dev mode exception:** In incremental rebuilds (`BuildIncremental`), data reload errors are warnings — stale data is preserved so the dev server doesn't crash on a transient edit. The initial build remains strict.

**Directory-file stem collisions are build errors (issue #983).** If a file and a non-empty subdirectory share the same stem (e.g., `data/nav.yaml` and `data/nav/` containing data files), the build fails. Both claim the key `"nav"` — the file would produce a data value, the directory would produce a nested namespace map. Same collision semantics: no priority system, the user must resolve it by renaming. **Exception:** a file coexisting with an empty directory of the same stem (e.g., `nav.yaml` + empty `nav/`) is not a collision — the empty directory produces no key (issue #1019).

**External data files** — Files outside the `data/` directory can be mapped into the data namespace via config:

```yaml
data:
  files:
    cem: "../custom-elements.json"
    tokens: "node_modules/@rhds/tokens/json/rhds.tokens.json"
```

Each key becomes a `site.data.*` entry: `site.data.cem`, `site.data.tokens`. Paths are resolved relative to the project root. The file is parsed by extension (`.json`, `.yaml`, `.yml`, `.toml`, `.csv`) using the same parsers as `data/` directory files.

External data files are loaded alongside `data/` directory files during the data loading step — they share the same `site.data.*` namespace. Templates access external data identically to local data (`{{ site.data.cem.schemaVersion }}`). Moving a file between `data/` and external config is a config change, not a template change.

**Collision handling:** If an external file key matches a `data/` directory file stem (e.g., `cem` key in config AND `data/cem.json` on disk), the build fails with the same collision error as two `data/` files sharing a stem. The user controls key names — choose keys that don't conflict with filenames in `data/`.

External file not found is a build error — not a warning, not silently skipped. The config explicitly declares the file; if it doesn't exist, the build fails.

#### Data files preserve author key order (issue #1262)

**A data file's keys reach templates and plugins in the order the author wrote
them, whatever the file format.** Format is a serialization detail; it must not
change the meaning of the data. Today only JSON preserves order, so renaming
`nav.json` to `nav.yaml` silently reorders a nav menu — byte-identical content,
different output.

Measured on `d9c7cfe`, one file saved three ways, keys written `zebra, apple,
middle`:

| Format | Liquid |
|---|---|
| YAML | sorted |
| TOML | sorted |
| JSON | **file order** |

Liquid is where the split shows, because it consumes `*ordered.Map` directly.
Plugins see the same split — `alloy.data` is JSON-serialized from Go, and
`*ordered.Map` has a `MarshalJSON` that preserves order while `encoding/json`
sorts plain map keys:

```
file order for both:   zebra apple middle
plugin sees   YAML: apple middle zebra      JSON: zebra apple middle
```

**Scope: data files only.** The rule applies to every file loaded through
`data.LoadFileAny` — the `data/` directory at any depth, and external files
declared under `data.files`. It deliberately does **not** extend to:

- **`_data.yaml` cascade files.** `cascade.DeepMerge` and
  `cascade.PageContext.Get` type-assert `map[string]interface{}` on both sides of
  a merge. An `*ordered.Map` fails that assertion and the merge silently degrades
  from "deep-merge nested keys" to "overlay replaces base", dropping keys with
  no error. Measured:

  ```
  plain  base + overlay  ->  map[cfg:map[a:1 b:99]]   ← "a" survives
  ordered base           ->  map[cfg:map[b:99]]       ← "a" silently dropped
  ```

  The cascade is out of scope *because* of this, not by oversight. Extending
  order preservation to `_data.yaml` requires teaching both functions about
  `*ordered.Map` first; doing it in either order but this one loses data.

- **Front matter.** `content.ParseFrontMatter` dispatches to its own per-format
  parsers (`parseYAMLFrontMatter`, `parseTOMLFrontMatter`, `parseJSONFrontMatter`),
  none of which share this loader — so none is touched by this change, JSON front
  matter included. Hook results are flattened by `convertedFrontMatter` before
  rendering, so ordered front matter would not survive to a template anyway, and
  page metadata is addressed by name rather than iterated in authored order.

#### Per-format requirements

**YAML** — decode through the `yaml.Node` API, building an `*ordered.Map` at
every mapping level rather than calling `Decode` on a mapping node (which
produces a plain map and loses the order again at that level).

**A node walk bypasses `yaml.Unmarshal`, so every semantic that decoder applied
must be reapplied.** Two are load-bearing and neither is free:

- **Duplicate mapping keys stay a fatal error.** `yaml.Unmarshal` rejects them;
  decoding into a `yaml.Node` does not, and a plain `Content` loop silently lets
  the last value win. Verified against the built CLI on `d9c7cfe`:

  ```
  Error: ... parsing YAML .../dup.yaml: yaml: unmarshal errors:
    line 3: mapping key "a" already defined at line 1
  ```

  Losing that check would turn a malformed file into a silently-accepted one,
  contradicting "Malformed data files are build errors (issue #982)". The error
  must still name the duplicate key so the author can find it.

- **Merge keys and aliases stay resolved.** `yaml.Unmarshal` expands `<<: *base`
  into the parent mapping; a node walk leaves a literal `<<` key holding the
  merged map, and the merged-in keys never appear at all. Verified on `d9c7cfe`,
  where `derived` with `<<: *base` and a local override renders `x=1 y=99`.
  Alias nodes must be followed for scalars and collections alike.

Scalar types must be identical to what `yaml.Unmarshal` produces today. Verified
across the full scalar range — `time.Time` for both `2026-04-10` and
`2026-04-10T14:30:00Z`, `int`, `float64`, `bool`, `nil`, and quoted vs bare
strings all decode identically through both paths. Date fidelity is load-bearing:
page sorting and `date` filters depend on `time.Time`, and a silent demotion to
`string` would break them.

**TOML** — `MetaData.Keys()` reports document order, but as a flat list of dotted
paths for the whole document, with **array-of-tables elements indistinguishable**:

```
items
items.name
items          ← second [[items]], same key, no index
items.name
```

Order within an array-of-tables element is therefore not recoverable from
`Keys()` alone and must come from the element's own decode.

**Inline tables in an array keep their own order too (issue #1414).** Every inline
table in an array keeps the order its keys were written in, like a `[[table]]`
does. That holds at any depth:
- an array of inline tables (`items = [{z = 1, a = 2}, {a = 3, z = 4}]` gives
  `z a`, then `a z`);
- an inline table inside one (`[{n = {y = 1, x = 2}}, {n = {x = 3, y = 4}}]`);
- an array inside an inline table (`t = {list = [...]}`);
- arrays of arrays (`[[{...}], [{...}, {...}]]`);
- mixed arrays (`[1, {...}, "s", {...}]`) and empty tables (`[{}, {...}]`);
- dotted keys inside an inline table (`{p.y = 1, p.x = 2}`), including a dotted
  key that comes back after another key (`{p.z = 1, q = 2, p.y = 3}` keeps `p`'s
  keys as `z y`);
- an inline array inside a `[[table]]` element. A later element of that
  `[[table]]` may write keys under the same path (`x = []`, then `x.child = {...}`
  in the next element): those keys belong to the later element (issue #1425).

`Keys()` lists an inline array's tables one after another, with no index and no
marker between them:

```
items
items.z
items.a
items.a        ← second table starts here; nothing says so
items.z
```

A repeated key is not a reliable boundary: in `[{b = 1, c = 2}, {a = 3, b = 4}]`
the second table starts with `a`, which the first table doesn't have. The decoded
array gives the boundaries instead: it says how many tables there are and which
keys each one has, so the key list can be matched against them table by table.

Before #1414, every table in an inline array took the first table's order. A
table whose first key the first table didn't have came out with that key last.
The same path can be a `[[table]]` array in one `[[table]]` element and an inline
array in another (`[[rows.x]]` in one `rows`, `x = [...]` in the next). Each keeps
its own rule: every `[[rows.x]]` table keeps its order, and so does every inline
table. `MetaData.Type` reports one type per path, the last one written, so it
can't tell them apart on its own. That holds whichever comes first (issue #1434):
- `[[x]]` tables, then an inline array (#1428);
- an inline array, then `[[x]]` tables, where every write to the path reads as
  `ArrayHash`;
- inline arrays in several elements before a `[[x]]` one;
- an inline array in an element between two that write `[[x]]` tables.

A fix must not change other tables. A table written after one of its sub-tables
(`[a.b.c]`, then `[a.b]`) repeats a key in `Keys()` too, and keeps its own order
today.
Tests: "Inline tables in a TOML array keep their own key order (issue #1414)" in
`internal/data/toml_inline_order_test.go`, with `testdata-keyorder/order-inline-arrays.toml`,
`testdata-keyorder/order-table-after-subtable.toml` and `testdata-keyorder/order-mixed-array-kinds.toml`.

**TOML array-of-tables must be normalized to `[]interface{}`.** `toml.Decode`
returns them as a typed `[]map[string]interface{}`. Normalizing keeps every
container a loader emits to the three output shapes below, so each element can
become an `*ordered.Map`.

**CSV** is unchanged. `LoadCSV` returns `[]map[string]string`: row order is
already preserved, and column order is not represented at all. Preserving column
order would mean changing the row type, which is a larger change with no
demonstrated demand — out of scope, and stated here so the omission is a decision
rather than an oversight.

#### Output shapes

The loaders must emit only `*ordered.Map`, `[]interface{}`, and scalars — the
same alphabet as `ordered.UnmarshalJSONValue` and `ordered.RewrapValue`.
`internal/data/key_order_test.go` pins it for the loaders, where the YAML and
TOML producers live; the TOML array-of-tables case is what it catches.

#### What does not change

- **Dot notation** — `{{ site.data.pkg.version }}` keeps working.
- **Error handling.** Malformed data files remain fatal, stem collisions remain
  fatal, and a missing external file remains fatal (§ "All data directory errors
  are fatal").
- **`LoadFile`**, which returns `map[string]interface{}` for callers that want a
  plain map, keeps that signature and keeps flattening via `ToGoMap`.

---

## 1b. Permalinks and URL Customization

### Permalink Resolution

Permalink patterns are **not configured at the site level**. There is no `permalinks:` key in `alloy.config.yaml`. URL patterns are section-level data that belongs in `_data.yaml` — sections own their own URL structure. The `Config` struct must not have a `Permalinks` field. The config loader must silently ignore an unknown `permalinks:` key in old config files (backward compatibility — issue #832).

**Resolution order:**
1. Front matter `permalink:` (always wins)
2. `_data.yaml` cascade `permalink:` (section-level pattern)
3. `DefaultFromPath` — file path maps directly to URL (`content/about.md` → `/about/`)

**Section-level patterns via `_data.yaml`** — use token replacement for section-wide URL patterns:

```yaml
# content/blog/_data.yaml — all blog posts get date-based URLs
permalink: "/:year/:month/:slug/"
```

This cascades to all pages in `content/blog/` and subdirectories. A post at `content/blog/my-post.md` with `date: 2026-04-10` becomes `/2026/04/my-post/`. To include the section prefix: `permalink: "/blog/:year/:month/:slug/"` or `permalink: "/:section/:year/:month/:slug/"`.

**Nested `_data.yaml` overrides** — a subdirectory's `_data.yaml` can override the parent's permalink pattern, typically to add dynamic tokens that the file system can't express. Each page resolves its permalink from the nearest `_data.yaml` in the directory tree (issue #910):

```yaml
# content/blog/_data.yaml — simple slugs for static pages
permalink: "/blog/:slug/"

# content/blog/posts/_data.yaml — date-based URLs for blog posts
permalink: "/blog/:year/:month/:slug/"
```

A static page at `content/blog/about.md` resolves to `/blog/about/` (parent pattern). A post at `content/blog/posts/first-post.md` with `date: 2026-04-10` resolves to `/blog/2026/04/first-post/` (nested override with date tokens). When a nested `_data.yaml` has no `permalink` key, the parent's pattern cascades down unchanged — `LoadDirectoryCascade` merges parent data into child entries. The pipeline must resolve permalinks using per-page cascade data from `cascade.FindCascadeData`, not a flat section-name-only map.

**Available tokens:**

| Token | Value | Example |
|---|---|---|
| `:year` | Content date (4-digit) | `2026` |
| `:month` | Content date (2-digit) | `04` |
| `:day` | Content date (2-digit) | `10` |
| `:slug` | Slugified title or filename | `my-first-post` |
| `:title` | Raw title from front matter | `My First Post` |
| `:section` | Top-level content directory | `blog` |
| `:filename` | Source filename without extension | `my-first-post` |

**slug in a _data.yaml (issue #1572).** A `_data.yaml` can't set a page's slug. Its keys reach each page's front matter after the page's URL is worked out, so a `slug` there never reached `:slug`, but it did reach `page.slug`: with `slug: foo` in `content/blog/_data.yaml`, every page in the folder showed `foo` while building to its own URL, and links built from `page.slug` pointed at `/blog/foo/`. Now `page.slug` ignores a `slug` from a `_data.yaml` and stays the page's `:slug` value: its own front matter `slug`, else its slugified title, else its file name (issue #1569). The build prints a warning, once for each `_data.yaml` that sets `slug`, naming the file. `alloy dev` loads those files again on each rebuild, but doesn't repeat the warning. The build doesn't fail, and URLs don't change. Depends on #1569. A `patch` changeset.

**Front matter permalinks containing `{{ }}` trigger template rendering** — renders with Liquid, ~50µs per page. **A template permalink that renders to an empty or whitespace-only string is a fatal build error** — distinct from `permalink: false` which is an intentional opt-out:

```yaml
---
title: "My Post"
permalink: "/{{ page.customField | slugify }}/{{ page.date | date: '%Y' }}/"
---
```

A missing field renders as an empty string, following Liquid's default.

**Token and template modes are mutually exclusive.** When `{{` is detected in a permalink, the entire string is a template expression. Token syntax (`:year`, `:slug`, etc.) is not processed — `:year` would appear as literal text. Every token has a template equivalent:

| Token | Liquid equivalent |
|---|---|
| `:year` | `{{ page.date \| date: '%Y' }}` |
| `:month` | `{{ page.date \| date: '%m' }}` |
| `:day` | `{{ page.date \| date: '%d' }}` |
| `:slug` | `{{ page.slug }}` |
| `:title` | `{{ page.title }}` |
| `:section` | `{{ page.collection }}` |

`:filename` has no direct template equivalent — use `{{ page.slug }}` or a custom front matter field instead.

**`page.slug` (issue #1569).** `page.slug` gives the same value as the `:slug` token: the front matter `slug`, else the slugified title, else the file name without its extension. A number `slug`, such as `slug: 2024`, counts as its text everywhere: `page.slug`, a template permalink and the `:slug` token all give `2024`. So does a number a plugin sets, on a page it adds in `onPagesReady` or on any page in `onContentLoaded` (issue #1600). Before #1569, the `:slug` token skipped a number slug and used the title, so such a page under a `:slug` pattern moves, for example from `/blog/2026/hello-there/` to `/blog/2026/2024/`. It holds wherever `page.slug` is read: a template permalink, a layout, and each page in a collection (`collections.*`). Before #1569, `page.slug` was empty unless front matter set `slug`, so `"/articles/{{ page.slug }}/"` built `/articles/` and a layout printed nothing. A layout that used `{% if page.slug %}` to see whether front matter set a slug now always sees one. A `patch` changeset: a template permalink with `{{ page.slug }}` on a page without `slug:` now has the slug in its URL, so that URL changes. It also holds on pages whose slug comes from elsewhere: when directory data sets `title`, `page.slug` is still the `:slug` in the page's URL (the page's own title, else its file name); on pagination pages, only a one-item page (`perPage: 1`) whose URL comes from its own permalink template gets its own slug, from its rendered title (`Person {{ person.name }}` → `person-alpha`); every other pagination page takes the source page's slug, even when directory data sets a title (`content/posts.md` under `title: News` gives `posts` on `/posts/`, `/posts/page/2/` and so on), and so does a one-item page whose title or slug alone has template syntax, since it keeps the source page's URL; a taxonomy page gets its URL's last part (`/tags/` → `tags`, `/tags/news/` → `news`), in every list it's in, in every language; and a slug an `onContentLoaded` hook sets is what the layout and `site.pages` show. A hook's slug doesn't move the page: its URL was already worked out, as before #1569.

**Template context** contains `page.*` — all front matter fields plus `date`, `slug`, `collection`, and `summary`. `page.url` is **not** available (it is the value being computed). `site.*` and `collections.*` are not available — permalink resolution runs before the full site context is built.

**Static front matter overrides** are also token-free fast path:

```yaml
---
permalink: "/custom/path/here/"     # Static, no rendering needed
slug: "custom-slug"                 # Override just the :slug token
---
```

Pages without a `permalink` in front matter or `_data.yaml` cascade use `DefaultFromPath` — the file path maps directly to the URL (`content/blog/my-post.md` → `/blog/my-post/`).

### Index Files

Index files (`index.md`, `index.html`) are directory landing pages and resolve to their parent directory path by default, **skipping** cascade permalink patterns:

- `content/index.md` → `/` (site root)
- `content/blog/index.md` → `/blog/` (section landing)
- `content/blog/second-post/index.md` → `/blog/second-post/` (page bundle)

This prevents a `_data.yaml` permalink pattern from turning `content/index.md` (title: "Home") into `/home/` instead of `/`.

**Front matter `permalink:` still overrides** — useful when the site is served from a subdirectory:
```yaml
---
title: "Home"
permalink: "/docs/"   # site lives at example.com/docs/
---
```

The lookup order for index files is:
1. Front matter `permalink:` (if set) — always honored
2. `DefaultFromPath` — strips `/index` suffix, returns directory path

Non-index files follow the full chain: front matter `permalink:` → `_data.yaml` cascade `permalink:` → `DefaultFromPath`.

**Performance:** 3000 pages with token replacement ≈ 1ms. Only pages with `{{ }}` in their permalink pay the template rendering cost (~50µs each). Pages without `{{` skip the template engine entirely — zero overhead.

### A permalink is a path (issue #1672)

A page is part of this site, so its `permalink` has to be a path. One that starts with a scheme, such as `https://x.example/a/`, or with `//`, stops the build. The error names the page and the permalink, and says that it must be a path. That goes for each way to set one: front matter, `_data.yaml`, a template, and the pages that pagination makes per item.

Before #1672, such a page was written to `_site/https:/x.example/a/`, and the sitemap had `http://localhosthttps://x.example/a/`.

A `minor` changeset with a migration note, since a build that passed can now fail: use a path, or `permalink: false` for a page that shouldn't be written.

### A URL stays in the output directory (issue #1773)

A page's URL and its aliases say where Alloy writes, so they may not leave the output directory (issue #1254). `/../out/` and `/x/../../out/` do, and stop the build before the output is cleaned or anything is written. The error names the page and the URL, and says that it writes outside the output directory.

That goes for each way to get a URL: a `permalink` in front matter or `_data.yaml`, with tokens, a template or neither; a `slug` in a pattern; the pages that pagination makes, `pagination.path` included; `aliases`; a page that a plugin adds in `onPagesReady`; a taxonomy's name and permalink; and a language's code. For the ones that come from the config file, the error shows the value, since no page is at fault. On a site with languages, the URL is checked before the language's prefix is added: `permalink: /../about/` in `content/fr/` is an error, not `/about/`.

A URL with `.` or `..` in it that stays inside is cleaned up: `/x/../about/` is `/about/` in `page.url`, the sitemap, links and conflicts. The same goes for an alias. Only a part of the URL that is `.` or `..` counts, so `/v1..v2/` stays as it is.

In `alloy dev`, a rebuild with such a URL shows the error in the overlay and writes nothing outside, as with other build errors.

Before #1773, the page was written outside the output directory and the build passed. An alias could replace the project's own files. A `minor` changeset with a migration note, since a build that passed can now fail: use a path inside the site. To write files elsewhere, copy them from `_site` after the build.

### `permalink: false`

Process the page (include it in collections, make its data available) but don't write an output file. Useful for data-only pages that feed into other pages via collections:

```yaml
---
title: "Shared Config"
permalink: false
layout: false
sharedData: "value available in collections but no output page"
---
```

### Aliases

A page can be output at multiple paths. Aliases are additional output locations for the same rendered content — not redirects.

```yaml
---
title: "About Us"
permalink: "/about/"
aliases:
  - /about-us/
  - /team/
---
```

This writes the same rendered HTML to `_site/about/index.html`, `_site/about-us/index.html`, and `_site/team/index.html`. Three identical files. No redirects, no meta refresh — Alloy doesn't know or care what server the site runs under.

Aliases are included in the pre-build validation pass. If an alias conflicts with another page's output path, the build fails with a conflict error.

---

## 1c. Pagination and Virtual Pages

### Pagination — Two Use Cases, One Mechanism

Pagination serves both paginated list pages AND virtual page generation. The difference is `perPage`:

- **`perPage` omitted or `1`** — one page per item (virtual pages). This is the default.
- **`perPage > 1`** — items are chunked into groups, one page per chunk (paginated list).

**Virtual pages from data** (default, `perPage: 1`):

```yaml
---
pagination:
  data: site.data.team          # From data/team.yaml
  as: member
permalink: "/team/{{ member.slug }}/"
---
<h1>{{ member.name }}</h1>
<p>{{ member.role }}</p>
```

One template + 20 team members in data → 20 output pages. No content files needed. `perPage` defaults to 1 — no need to specify it.

**Paginated list page** (`perPage > 1`):

```yaml
---
layout: article-list
pagination:
  data: collections.articles
  perPage: 10
  as: articles
permalink: "/articles/"
---
{% for article in articles %}
  <h2><a href="{{ article.url }}">{{ article.title }}</a></h2>
  <p>{{ article.summary }}</p>
{% endfor %}

{% if pagination.previousPage %}<a href="{{ pagination.previousPage }}">Previous</a>{% endif %}
{% if pagination.nextPage %}<a href="{{ pagination.nextPage }}">Next</a>{% endif %}
```

47 articles with `perPage: 10` → 5 pages:
- `/articles/` — articles 1-10 (first page, no segment)
- `/articles/page/2/` — articles 11-20
- `/articles/page/3/` — articles 21-30
- `/articles/page/4/` — articles 31-40
- `/articles/page/5/` — articles 41-47

Alloy appends the page segments automatically. The `permalink` defines the base URL. The page path segment is configured globally:

```yaml
# alloy.config.yaml
pagination:
  path: "page"           # default — /articles/page/2/, /articles/page/3/
```

The user can change the segment word (`path: "p"` → `/articles/p/2/`, `path: "seite"` → `/articles/seite/2/`). First page always outputs at the base permalink with no segment.

**A permalink from the item alone (issue #1675).** With `perPage: 1`, the whole permalink can come from the item: `permalink: "{{ product.url }}"`. Each page is at its item's URL. An item without one stops the build: `template permalink "{{ product.url }}" rendered to empty string for products.md`. The source page itself isn't written, so its own URL doesn't count.

Before #1675, such a permalink always stopped the build. A `patch` changeset.

**Outputs and aliases (issue #1669).** The pages that pagination makes get these from their source:

- `outputs`: each page is written in every format, next to its HTML: `/articles/index.json`, `/articles/page/2/index.json`.
- `aliases`: they go to the first page. An alias is one URL, so it can't go to each of them.

Before #1669, both did nothing on a paginated page. A `patch` changeset.

### Pagination Context

Templates with pagination receive a `pagination` object:

```liquid
{{ pagination.pageNumber }}    -- current page (1-based)
{{ pagination.totalPages }}    -- total page count
{{ pagination.previousPage }}  -- URL of previous page (nil if first)
{{ pagination.nextPage }}      -- URL of next page (nil if last)
{{ pagination.first }}         -- URL of first page
{{ pagination.last }}          -- URL of last page
{{ pagination.items }}         -- items on current page (aliased via 'as' key)
```

### Front Matter Interpolation

When generating virtual pages (`perPage: 1`), string-valued front matter fields that contain template tags (`{{ }}` or `{% %}`) are interpolated using the pagination `as:` variable context. This allows dynamic page metadata:

```yaml
---
title: "{{ member.name }}"
heading: "About {{ member.name | upcase }}"
description: "Profile page for {{ member.name }}"
layout: default
pagination:
  data: site.data.team
  perPage: 1
  as: member
permalink: "/team/{{ member.slug }}/"
---
```

For a team member `{name: "Alice", slug: "alice"}`, the virtual page gets:
- `page.title` → `"Alice"`
- `page.heading` → `"About ALICE"`
- `page.description` → `"Profile page for Alice"`
- `page.url` → `"/team/alice/"`

**Rules:**
- Only string-valued front matter fields are interpolated. Non-string values (numbers, booleans, arrays, maps) are left unchanged.
- Only fields containing `{{ }}` or `{% %}` markers are rendered through the template engine. Fields without markers skip the renderer entirely — no performance cost.
- Interpolation uses the same template engine and renderer as permalink processing. Full Liquid syntax is supported, including filters.
- **Unknown filters in partials (issue #1607).** An unknown filter fails the build wherever it's used: in a layout, in content, and in a partial, whether it's used with `{% include %}` or `{% render %}`, for each item of a list, or from another partial. Before #1607, a partial used with `{% render %}` printed the value unfiltered and the build passed, since the context `{% render %}` makes for it didn't get the strict filter setting. A `minor` changeset with a migration note: a build that passed with a misspelled filter in a rendered partial now fails.
- **A field that fails to parse or render fails the build (issue #1294).** For example, an unknown filter (`{{ member.name | upcse }}`) or an unclosed tag (`{{ member.name `). `Build` and `BuildIncremental` return the error, and in `alloy dev` it shows in the error overlay. The error reads `front matter interpolation for <page> field "<field>": <Liquid error>`, where `<page>` is the source content file (e.g., `team.md`). Before #1294, Alloy logged a warning and kept the raw template text, so every generated page shipped with it.
- The template context contains only the `as:` variable (e.g., `{member: item}`). `site.*`, `page.*`, and `collections.*` are not available during front matter interpolation — this runs at pagination time, before the full template context is built.
- Skipped fields: `permalink` (already processed), `layout`, `pagination`, and any key starting with `_` (internal transport keys such as `_paginationCtx`, `_paginationAs`, `_paginationData`).
- Only applies to virtual pages (`perPage: 1`). Paginated list pages (`perPage > 1`) do not interpolate front matter — the `as:` variable is a list, not a single item.

---

## 1d. Auto-Generated Output Files

### Built-in (no plugins needed)

**Sitemap** (`_site/sitemap.xml`):
Auto-generated from all published pages. Configurable in config:
```yaml
sitemap:
  changefreq: "weekly"
  priority: 0.5
```
Per-page override via front matter: `sitemap: { priority: 0.8 }` or `sitemap: false` to exclude a single page.

**A page's address in the sitemap (issue #1779).** `sitemap.xml` lists each page where it is. A page at a file, such as `/f.html` or `/feed.xml`, has no slash at the end. Any other has one, also when its `permalink` doesn't. A page with `permalink: false` isn't written, so it isn't listed. A `permalink` without a slash at the start gets one: `about/` is `/about/`, in `page.url` and everywhere else too. Before #1779, the sitemap had `https://example.com/f.html/`, `https://example.comabout/`, and the homepage for a page with `permalink: false`. A `patch` changeset.

A whole number counts as well: `priority: 1` gives `<priority>1.0</priority>`, as `1.0` does, in every front matter format (issue #1689). Before #1689, it was ignored. A `patch` changeset.

Disable sitemap generation entirely at the site level:
```yaml
sitemap: false
```

`false`, `true` and the object work the same in YAML, TOML and JSON configs. Before #1688, only YAML took `false` and `true`: the other two stopped the build with a type error. A `patch` changeset.

**RSS/Atom Feed**:
Feeds are **not auto-generated** and have no dedicated feed system. They use the standard multi-format output mechanism — a content page declares `outputs: ["html", "xml"]` and a matching format layout (e.g., `layouts/blog.xml.liquid`) renders the feed XML. The template has access to the same `collections.*`, `taxonomy.*`, and `site.*` context as any other template. No `feed:` config block exists.

See §1e (Output Formats) for the multi-format rendering pipeline.

---

## 1e. Output Formats

Liquid is format-agnostic — templates can output HTML, JSON, XML, plain text, or anything else. Everything in `layouts/` is a template — rendered by Liquid.

### Template File Extensions

All templates are Liquid. The file extension before `.liquid` determines the output format. Alloy looks for `.liquid` files first and falls back to the bare extension, which is also read as Liquid:

```
layouts/feed.xml.liquid         → rendered by Liquid, outputs XML
layouts/api.json.liquid         → rendered by Liquid, outputs JSON
layouts/default.liquid          → rendered by Liquid, outputs HTML (default)
layouts/default.html            → used when there is no default.liquid; read as Liquid
```

If Alloy finds no `.liquid` file, it falls back to the bare extension and parses it as Liquid. This fallback applies to all **automatic** layout lookup candidates — the "post", section-name, and "default" steps in `ResolveLayout`, and all candidates in `ResolveLayoutForFormat` and `ResolveTaxonomyLayout`. At each candidate step, the resolver tries `<name>.liquid` first, then the bare extension form `<name>.html` (or `<name>.json`, `<name>.xml` for format layouts). Layout chain parent references (`layout:` inside layout files) are explicit names, not automatic candidates — they follow the bare-name vs. extension-bearing rules below.

**Explicit layout names distinguish bare names from extension-bearing filenames.** When a layout name is set via front matter `layout:`, `_data.yaml` cascade `layout:`, or layout chain parent references (`layout:` inside layout front matter):

- **Bare name** (no recognized extension) — e.g., `layout: "base"`. The resolver tries `base.liquid` first, then `base.html` (same fallback as auto candidates). If the file does not exist, the build errors — the resolver does not fall through to auto candidates.
- **Extension-bearing name** (has a recognized template/output extension) — e.g., `layout: "base.html"`, `layout: "base.liquid"`, `layout: "feed.xml"`. The name is used as a literal filename. No extension is appended, no fallback is attempted. If the file does not exist, the build errors.

Recognized extensions for this purpose are `.liquid`, `.html`, `.xml`, `.json`, and `.txt` — the Liquid extension and the output format extensions Alloy supports. Any other extension (e.g., `.md`) is treated as part of a bare name.

The same rules apply uniformly to all layout name sources: front matter `layout:`, cascade `_data.yaml` `layout:`, and `layout:` directives inside layout files (layout chaining).

Alloy does not inspect file contents — every file it finds is parsed as Liquid. A file with syntax Liquid can't parse fails the build with Liquid's parse error.

### Multiple Output Formats

Content files can specify which output formats to generate:
```yaml
---
title: "My Post"
outputs: ["html", "json"]     # Generate both /my-post/index.html and /my-post/index.json
---
```

The corresponding layout must exist for each format. Format layout resolution uses the same chain as HTML layout resolution with the output format infixed. There is no separate algorithm — one function, one lookup order. At each step, Alloy tries `<name>.<format>.liquid` first, then `<name>.<format>` (bare extension fallback, same as the HTML chain).

A blog child page (`content/blog/my-post.md`) with `outputs: ["html", "json"]` and a date-based permalink section resolves the JSON layout as:
1. `layouts/<front-matter-layout>.json.liquid` (if `layout:` set in front matter or `_data.yaml` cascade)
2. `layouts/post.json.liquid` (date-based section child — same as the HTML chain's "post" step)
3. `layouts/default.json.liquid` (fallback)
4. Build error

This mirrors the HTML chain exactly: front matter > post (date-based child) > section name (index page) > default. The `layout: false` directive suppresses format outputs the same way it suppresses HTML output. There is no `single` concept — Alloy explicitly rejects Hugo's `single` vs `list` distinction (see Layout Lookup Order below).

**Extension-bearing layout names are incompatible with format outputs.** When a page declares `outputs: ["html", "json"]` (or any multi-format output), the layout name must be a bare name (e.g., `layout: "article"`) so the format infixing logic can produce `article.json.liquid`, `article.xml.liquid`, etc. Extension-bearing names (e.g., `layout: "article.liquid"`, `layout: "article.html"`) bypass format infixing and would silently serve the wrong template for non-HTML formats. Alloy prevents this with a build error:

> extension-bearing layout "article.liquid" cannot be used with format outputs; use `layout: article` instead

This applies to both front matter `layout:` and `_data.yaml` cascade `layout:`. Extension-bearing layout names remain valid for HTML-only pages (the default when no `outputs` key is set).

---

## 1f. Content Lifecycle

### Draft / Future / Expired Content

Controlled via front matter:

```yaml
---
title: "Upcoming Feature"
draft: true                    # Excluded from build, visible in dev server only
publishDate: 2026-05-01       # Not published until this date
expiryDate: 2026-12-31        # Removed from output after this date
---
```

- **Default state is published.** If `draft` is `false` or not present, and `publishDate` is not set or is in the past, the page is published immediately. You opt into hiding content, not into showing it.
- `draft: true` → always excluded from `alloy build` and `alloy serve`. Visible only in `alloy dev` (dev mode always shows drafts so authors can preview their work). **A draft page ignores `publishDate` and `expiryDate` in dev mode** — it behaves as if it were published now. Date fields are still used for sort ordering within collections.
- `publishDate` in the future → excluded from `alloy build`, `alloy serve`, AND `alloy dev`. Future-dated pages are hidden everywhere until their publish date arrives. To preview a future-dated page, use `alloy dev --datetime` (below), or set `draft: true` — the draft flag overrides date filtering in dev mode.
- `expiryDate` reached → excluded from `alloy build`, `alloy serve`, and `alloy dev`. A page is live from its `publishDate` onward and expired from its `expiryDate` onward, so an old page that expires at the moment a new page at the same URL publishes is never live with it (issue #1554). To preview an expired page, set `draft: true`, or use `alloy dev --datetime`.
- All three interact with collections and pagination:
  - **Drafts**: excluded from `collections.*` in `alloy build` and `alloy serve`, **included** in `alloy dev` (so authors can preview paginated lists with draft content)
  - **Future `publishDate`**: excluded from `collections.*` in build, serve, and dev
  - **Past `expiryDate`**: excluded from `collections.*` in build, serve, and dev
  - **Pagination** always operates on the post-filtered collection. Lifecycle filtering happens first, then pagination chunks the remaining items. A paginated list of 47 articles with 3 drafts produces 5 pages of 10 in build/serve mode (44 items) but may produce different page counts in dev mode (47 items, drafts included).

### The site's time zone (issue #1553)

A site sets its time zone with a top-level key that takes an IANA zone name:

```yaml
timezone: America/Los_Angeles
```

Without it, Alloy reads a YAML or JSON date with no offset as UTC, so `publishDate: 2026-05-01` goes live at midnight UTC, 5 pm the day before in Los Angeles. With it, **every date follows the site's zone**, both when Alloy reads it and when it shows it:

- **Read in the zone:** a date without an offset, such as `2026-05-01` (midnight) or `2026-05-01 09:00:00`, means that wall-clock time in the site's zone. This covers:
  - front matter, built-in fields (`date`, `publishDate`, `expiryDate`) and custom ones alike, in YAML, TOML (local dates and date-times) and JSON (date strings in the built-in fields);
  - data files, in `data/` and in each folder's `_data.yaml`;
  - a date string given to the `date` filter;
  - `content.ParseDate`, used for a date a plugin hook returns.
- **Kept exact:** a date with an offset, such as `2026-05-01T09:00:00-07:00` or `...Z`, keeps that moment. It's still shown in the site's zone.
- **Shown in the zone:** the `date` filter, `"now"`, and the `:year`, `:month` and `:day` permalink tokens. A page dated `2026-05-02T05:00:00Z` on a site in Pacific/Honolulu shows May 1, 19:00, and its `:day` is `01`.
- **Going live:** `publishDate` and `expiryDate` are compared with the current moment, so once they're read in the zone, a page goes live at midnight in the site's zone.
- **No `timezone`:** as before, so existing sites build the same. A date without an offset is read as UTC, except an unquoted TOML local date or date-time, which gets the build machine's offset at the time of the build. A date with an offset is shown with that offset. `"now"` uses the build machine's zone. So such a site can build differently on two machines, or before and after a clock change, which `timezone` fixes, `timezone: UTC` included (issue #1604).
- **An unknown zone** fails the build with a message naming the key and the value, such as `timezone: unknown time zone "Mars/Olympus_Mons"`.
- **Alloy carries its own time zone database** (`time/tzdata`), so a build doesn't depend on the machine having one. It adds about 450 KB to the binary.

A YAML timestamp is decoded to a `time.Time` in UTC before Alloy sees it, so telling `2026-05-01` from `2026-05-01T00:00:00Z` needs the raw scalar from the `yaml.Node`. The future `--datetime` option (issue #1554) reads a value without an offset in the site's zone, the same way.

Docs: the key in `docs/content/configuration/index.md`; in `docs/content/content/front-matter.md`, that dates without an offset are read in the site's zone, and what they do without one; and the `date` filter. A `minor` changeset: a site that sets `timezone` has its offset-less dates move by its UTC offset, so a page can go live at a different moment and a date near midnight can change day in a URL.

### `alloy dev --datetime` (issue #1554)

`alloy dev --datetime <moment>` shows the site as it will be, or was, at that moment:

```sh
alloy dev --datetime 2027-03-01
```

- **Pages are filtered against the given moment** instead of the current time: a page shows when its `publishDate` has arrived and its `expiryDate` hasn't been reached. Collections, taxonomies and pagination follow, since they work from the filtered pages.
- **Drafts work as they do now:** included in `alloy dev` whatever their dates, unless `--no-drafts` is passed.
- **`"now"` in templates is the given moment,** so a preview looks like the site will on that day. Plugins keep their own clock: Alloy doesn't control JavaScript's `Date`.
- **The moment stays fixed** while `alloy dev` runs. Full and incremental rebuilds use the same moment.
- **The startup output says which moment is shown,** in RFC 3339 in the site's time zone: `Showing the site as of 2027-03-01T00:00:00Z`.
- **Only `alloy dev` takes it.** `alloy build` and `alloy serve` always use the real time.
- **Without the option,** nothing changes.

Formats, the ones front matter dates take:

| Format | Example | Read as |
|---|---|---|
| Date | `2027-03-01` | Midnight at the start of that day in the site's time zone |
| Date and time | `"2027-03-01 09:00:00"` | That time in the site's time zone |
| Date, time and offset (RFC 3339) | `2027-03-01T09:00:00-07:00` or `2027-03-01T16:00:00Z` | That exact moment |

The site's time zone is `timezone` (issue #1553), or UTC without it. Any other value stops the command before it builds, with an error that names `--datetime`, the value and the three formats: `invalid --datetime "tomorrow": use 2027-03-01, "2027-03-01 09:00:00" or 2027-03-01T09:00:00-07:00`.

**Why a moment, and not an option that shows every page.** An old page that expires on March 1 can share its URL with a new page that publishes on March 1. Showing both at once fails with an output path conflict. Filtering by a moment keeps them apart, and a conflict that does show up is one the build on that date would hit too. That's also why a page is expired from its `expiryDate` onward (see above): before, both pages were live at exactly that instant, which `--datetime 2027-03-01` always hits.

Docs: the option and its formats in `docs/content/cli/index.md`; in `docs/content/content/lifecycle.md` and `docs/content/content/front-matter.md`, `--datetime` as the way to preview a dated page, next to `draft: true`. A `minor` changeset, which also says that a page is now expired from its `expiryDate` onward.

### Content Summaries

**Front matter `summary`** (highest priority):

```yaml
---
title: "My Post"
summary: "A short description of this post"
---
```

Supports HTML via YAML multiline strings:
```yaml
summary: |
  <h2>Custom formatted summary</h2>
  <p>With full HTML support</p>
```

If no `summary` in front matter, `page.summary` is `nil`. Alloy does not auto-generate summaries — the author provides one explicitly or the template handles the absence.

Available in templates as `{{ page.summary }}`.

**Summaries are static data — not template-rendered.** They do not pass through Liquid. Rendering summaries through the template engine would require coupling the content transformation and template rendering pipeline stages (or a two-pass render), both of which break pipeline independence and degrade incremental build performance — this is a known cause of slowdowns in 11ty.

### Dynamic Summaries

For display-time summary composition, build the summary in the list template rather than in the content file. The list template has full access to each page's front matter:

```liquid
{% for article in collections.articles %}
  <article>
    <h2><a href="{{ article.url }}">{{ article.title }}</a></h2>
    <p>By {{ article.author }} — {{ article.date | date: "%B %Y" }}</p>
    <p>{{ article.summary }}</p>
  </article>
{% endfor %}
```

Liquid's `{% capture %}` and Go's `{{ define }}` can compose summaries within a single template, but these are local variables — they do not feed back into the data cascade and are not accessible from other templates or collection loops.

### Table of Contents (`page.toc`)

Alloy automatically extracts the heading structure from each page during markdown rendering and exposes it as `page.toc` — a nested array of headings available in templates. Sites control the TOC markup; Alloy provides the data.

```liquid
<!-- layouts/partials/toc.liquid -->
<nav class="toc">
  {% for item in page.toc %}
    <a href="#{{ item.id }}">{{ item.text }}</a>
    {% if item.children.size > 0 %}
      <ul>
        {% for child in item.children %}
          <li><a href="#{{ child.id }}">{{ child.text }}</a></li>
        {% endfor %}
      </ul>
    {% endif %}
  {% endfor %}
</nav>
```

**Data structure** — Each entry in `page.toc` has:

| Field | Type | Description |
|---|---|---|
| `id` | string | The heading's `id` attribute (auto-generated slug or `{#custom-id}` override) |
| `text` | string | Plain text content of the heading (no HTML) |
| `level` | int | Heading level (2-6; h1 is excluded — it's the page title) |
| `children` | array | Nested headings one level deeper |

Nesting follows the heading hierarchy — h3s nest under h2s, h4s under h3s. The top-level array contains the shallowest headings (typically h2). Pages with no headings (or only h1) have an empty `page.toc`.

**Auto heading IDs** — Alloy enables goldmark's `parser.WithAutoHeadingID()` by default. Every heading gets a slugified `id` attribute automatically (e.g., "Getting Started" → `id="getting-started"`). Duplicate headings get a numeric suffix (`getting-started-1`). The algorithm is goldmark's default. This is a goldmark parser option and only applies to Markdown files — `.html` and `.liquid` content files are not processed for heading IDs. Configurable:

```yaml
content:
  markdown:
    goldmark:
      autoHeadingID: true   # default: true — every heading gets an id attribute
```

Set `content.markdown.goldmark.autoHeadingID: false` to disable auto-generated heading IDs. Headings render as plain `<h2>My Section</h2>` with no `id` attribute. Note: TOC anchor links (`#my-section`) won't work without heading IDs. For non-markdown content files that need heading IDs, use the `onContentTransformed` plugin hook to post-process the rendered HTML.

**Heading attributes** — Authors can override the auto-generated ID using the heading attributes syntax:

```markdown
## My Heading {#custom-id}
## My Heading {.custom-class}
## My Heading {#custom-id .custom-class}
```

Manual `{#id}` overrides take precedence over auto-generated IDs. Alloy enables `parser.WithAttribute()` alongside `parser.WithAutoHeadingID()`.

**Extraction** — TOC is extracted from the goldmark AST during markdown rendering (Phase 1, step 3), not from rendered HTML. This is fast and reliable — no HTML parsing pass needed. The AST contains the heading nodes with their auto-generated or attribute-overridden IDs.

**Important:** If a render hook (`render-heading.liquid`) modifies heading IDs in the HTML output, the TOC data will not reflect those changes — it reflects the AST-level IDs. To sync, use the `onContentTransformed` plugin hook to mutate `page.toc` after markdown rendering but before layout rendering. The hook receives `{ html, toc, path, url, frontMatter }` — modify `page.toc` and return the updated object (`frontMatter` is read-only context — the pipeline does not apply frontMatter modifications back from the return). For non-markdown pages (HTML, paginated data pages), `toc` will be empty — plugins can build it from the rendered HTML.

**Config:**

```yaml
content:
  markdown:
    toc: true     # default: true — generate page.toc for all pages
```

Set `content.markdown.toc: false` to disable TOC generation — `page.toc` will be nil for all pages. `RenderMarkdown` still returns TOC data (the AST walk cost is negligible), but the pipeline discards it when `toc: false`. This is independent of `content.markdown.goldmark.autoHeadingID` — disabling TOC does not disable heading IDs. Headings still get `id` attributes for anchor links even when TOC is off.

**Future option:** Configurable ID generation algorithm via a custom `parser.IDs` implementation, exposed as a config option. For v1, goldmark's default slugification is used.

---

## 1g. External Data Sources

### Overview

Alloy can fetch data from external sources at build time. Fetched data is parsed into structured Go types and injected into the data cascade as `site.data.*` — templates can't tell the difference between local files and fetched data.

### Two Modes: Built-in (Simple) and Plugin (Complex)

**Built-in `rest` and `graphql` types** handle simple, single-request fetches. No pagination, no auth, no multi-step aggregation — just a single HTTP call that returns all the data.

**`plugin` type** gives the plugin full ownership of data acquisition. The plugin handles URLs, authentication, pagination, error handling, and returns the final dataset. Alloy only caches the result and injects it into the data cascade.

### Configuration

```yaml
# alloy.config.yaml
sources:
  # Simple — built-in single REST call
  posts:
    type: "rest"
    url: "https://api.example.com/posts.json"
    cache: 3600
    as: "posts"                    # Available as site.data.posts

  # Simple — built-in single GraphQL call
  products:
    type: "graphql"
    endpoint: "https://api.example.com/graphql"
    query: |
      { products { id, name, price, slug } }
    cache: 1800
    as: "products"                 # Available as site.data.products

  # Complex — plugin owns everything
  blog:
    type: "plugin"
    plugin: "cms-posts"
    cache: 3600
    as: "blog"                     # Available as site.data.blog

  # Complex — plugin handles auth, pagination, aggregation
  users:
    type: "plugin"
    plugin: "alloy-postgres"
    cache: 3600
    as: "users"
```

### Built-in Fetchers (REST / GraphQL)

Single HTTP request. Response is parsed and injected into the data cascade.

**Format parsing:**

| Content-Type | Parser | Result |
|---|---|---|
| `application/json` | `json.Unmarshal` | maps/slices |
| `text/xml` / `application/xml` | `xml.Decode` | maps/slices |
| `text/csv` | `csv.Parse` | array of maps (header row = keys) |

GraphQL responses are automatically unwrapped — the `data` envelope is stripped so you get the clean payload.

**Error handling:** If the request fails or returns invalid data, the build fails with a clear error:

```
[alloy] ERROR Source "posts": fetch failed from https://api.example.com/posts.json
        HTTP 503 Service Unavailable
        Build aborted.
```

### Source headers from environment variables (issue #1559)

A `rest` or `graphql` source can send request headers. Secret values come from environment variables, so the config holds only their names:

```yaml
sources:
  weather:
    type: "rest"
    url: "https://api.example.com/forecast"
    headers:
      Authorization: "Bearer ${WEATHER_KEY}"
    as: "weather"
```

```sh
WEATHER_KEY=abc123 alloy build
```

- **`headers`** is a map of header names to values, on `rest` and `graphql` sources. Without it, nothing changes.
- **`${NAME}` in a value** is replaced with that environment variable when the request is made. `$${` writes a literal `${`. Alloy doesn't read a `.env` file.
- **A missing or empty variable** stops `alloy build` and `alloy serve`, before any request, with an error that names the source, the header and the variable. That holds even when the source has a saved copy. **`alloy dev` warns instead,** naming the same three, and leaves that source's data empty, so the rest of the site can be worked on. It does so with `--no-drafts` too. A `${` without a name and a `}` is a mistake in the config, and stops the build.
- **The value is never shown** in errors, warnings, `--verbose` output or the fetch cache (neither an entry's name nor its contents, issue #1560). That includes messages the service sends, such as a GraphQL error: they show `${NAME}` in its place. The one exception is a value shorter than 8 characters that the service repeats: replacing a value such as `1` everywhere would garble the message. A reply that contains the value isn't cached, and a warning says so, also when the value is short or comes back as a number.
- **Plugins see `${NAME}`,** not the value, in the config passed to `onConfig`. Templates, QuickJS plugins and WASM plugins still can't read environment variables.
- **No plain HTTP:** a header with a variable is never sent to an `http://` address, except to `localhost` and loopback addresses. The build stops with an error that names the source and says the address must use `https://`.
- **Redirects:** on a redirect to another host, Alloy drops all of the source's headers, not only `Authorization` and `Cookie` as Go's client does. Another port counts as another host, and so does a step from `https` to `http`. A `Host` header follows the same rule: a redirect to the same host keeps it.
- **A 401 or 403 reply** fails the build, as any failed fetch does (issue #1576), and the error gives the status and says that the service refused the credentials.
- **Requests have a timeout** of 30 seconds, for `rest` as `graphql` already had.

**Checking the output for leaked values.** A key can still reach a page if the service sends it back in its reply. After a build, and after each rebuild or recopied file in `alloy dev` and `alloy serve`, Alloy checks every file in the output, pages and copied files alike, on a site with no pages too, for the value of each variable named in `headers`. It looks at the files' names too, and for the value escaped for HTML, JSON or a URL. The check runs before `onBuildComplete`, so a plugin that deploys the site never gets one with a key in it. A match fails the build with a message that names the output file and the variable, never the value: `alloy serve` stops, and `alloy dev` shows a build error. Copying a file there keeps the last rebuild's error on the page. Values shorter than 8 characters aren't looked for, so a value such as `1` doesn't match everywhere. Keys that have to be in a page, such as a Google Maps browser key, go in a data file or front matter like any other value: they aren't named in `headers`, so the check doesn't see them. The check can't tell a key from a common word: with `X-Env: ${DEPLOY_ENV}` set to `production`, every page with that word fails the build. A value that isn't secret goes straight in the config.

**A key in a broken link (issue #1757).** A broken link warning prints the link as the page has it, and a partial rebuild in `alloy dev` checks the links before the output. So the warning and `.alloy/build-errors.json` have `${NAME}` in place of the value of each variable named in `headers`, as errors do, in every form the output check looks for. The output check's own error doesn't change. No changeset: both features are new in v0.13.0.

**A key in any other error (issue #1777).** The service can send a key back, and it can then be in a page's URL, or in a message from a plugin. So every error and warning of a build or rebuild has `${NAME}` in place of the value of each variable named in `headers`: in the terminal, in `.alloy/build-errors.json` and in `alloy dev`'s overlay, in the message, the file, the page and the markup. That includes a conflict, and a permalink that isn't a path or leaves the output directory. `url` and `linkedFrom` in `.alloy/page-manifest.json` have `${NAME}` too, since a rebuild in `alloy dev` writes that file even when the output check then fails. As everywhere, a value shorter than 8 characters isn't replaced. No changeset: `headers` is new in v0.13.0.

Docs: "External data sources" and the comparison table in `docs/content/content/data-files.md`, the `sources` section of the configuration page, and "Data Source Plugins" in `docs/content/plugins/node.md`. They say how to set a variable, that Alloy doesn't read a `.env` file, and that keys don't belong in the site's files. They also say that a value that isn't secret goes straight in the config. The "Security" section of `docs/content/plugins/node.md` warns that whatever a Node plugin returns to a template can end up in the public HTML, so a filter that returns `process.env.WEATHER_KEY` prints the key, and the output check can't see that. A `minor` changeset.

### Plugin Sources

For anything beyond a simple single-request fetch — paginated APIs, authenticated endpoints, databases, CMS adapters — use `type: "plugin"`. The plugin registers a source handler and owns the full data acquisition lifecycle.

**Source plugins are Tier 3 (Node) by nature.** They need network access, npm packages (HTTP clients, auth libraries, database drivers), and environment variables. WASM plugins (Tier 2) are sandboxed with no network access — they're better suited for filters and data transforms, not data fetching.

```javascript
// plugins/cms-posts.js (Node — Tier 3)
export default function(alloy) {
  alloy.source("cms-posts", async () => {
    const API_URL = process.env.CMS_API_URL;
    const TOKEN = process.env.CMS_TOKEN;

    let allPosts = [];
    let page = 1;
    let hasMore = true;

    while (hasMore) {
      const response = await fetch(`${API_URL}/posts?page=${page}`, {
        headers: { Authorization: `Bearer ${TOKEN}` }
      });
      const json = await response.json();
      allPosts = allPosts.concat(json.data);
      hasMore = json.meta.nextPage !== null;
      page++;
    }

    return allPosts;
  });
}
```

Alloy calls the plugin, receives the returned data, caches it (respecting the `cache` TTL from config), and injects it into the data cascade. The plugin handles URLs, auth, pagination, retries, and error handling internally.

### Caching

A source with `cache` (built-in or plugin) is cached to `.alloy/fetch-cache/` on disk:
- Cache survives process restarts
- `cache` value in config sets TTL in seconds
- If TTL has not expired, cached data is used without fetching

**A source with no settings (issue #1670).** `posts:` with nothing after it means the same as `posts: {}`. It has no `type`, so the build stops: `source "posts": unknown type "": use rest, graphql or plugin`. Before #1670, it crashed the build. A `patch` changeset.

**Caching `rest` and `graphql` sources (issue #1560).** Before #1560, `cache` had no effect on `rest` and `graphql` sources: every build fetched them again and nothing was written. The `rest` entry was named after its URL, so the save failed on the slashes and the error was dropped; the configured TTL wasn't used (it was always 3600); and `graphql` had no caching at all. Now:

- **A `rest` or `graphql` source with `cache: N`** is fetched once, then served from `.alloy/fetch-cache/` until the entry is N seconds old. The data a build reads from the cache is the data it would have fetched.
- **A source without `cache` is fetched on every build,** whatever its type. Nothing is written for a `rest` or `graphql` one; a plugin source's result is still saved, as before, but only read when `cache` is set. `cache: 0` or a negative `cache` works the same way.
- **An entry's identity** is a hash of the source's type, its URL or endpoint, its query, and its headers as written in the config (issue #1559): a header value such as `Bearer ${WEATHER_KEY}` counts with the variable's name, never its value, so no secret reaches the cache's file names or contents. So:
  - two sources never share an entry by mistake: two `graphql` sources with the same endpoint and different queries, or (with #1559) the same URL and different headers, get separate entries;
  - changing the address or query starts a new entry, so the old address's data isn't served;
  - changing only an environment variable's value doesn't start a new entry. `--refetch` gets fresh data.
- **The entry's file name** is that hash, made of letters, digits, `-`, `_` and `.` only, so it works on every platform whatever is in the URL (Windows allows no `:` or `?`) and never makes folders.
- **`--refetch` skips the cache** for `rest`, `graphql` and plugin sources, and saves the fresh result. `alloy build` takes `--refetch` too, as `alloy dev` and `alloy serve` do.
- **An entry that can't be saved** is a warning that names the source, and the build goes on with the fetched data, as it does for plugin sources.

Upgrade: a site that already sets `cache` on a `rest` or `graphql` source starts using it, so its data can be up to that many seconds old. The `patch` changeset says so and mentions `--refetch`.

**A source that fails to fetch fails the build (issue #1576).** A source whose data the build doesn't get stops the build, whatever its type, as a `plugin` source already did: a `rest` or `graphql` source that can't be fetched (an HTTP error status, for example), a `graphql` response with a non-empty `errors` array, with or without `data`; and a source whose `type` isn't `rest`, `graphql` or `plugin`, such as a typo, which is never fetched. The error names the source (`source "gq": …`), for GraphQL includes the server's messages (also when they come with an HTTP error status), and for an unknown type names the type. `alloy serve` follows its rule that any error that fails `alloy build` stops it: a source that's down when a file changes stops a running server. A source with `cache` isn't fetched again until its entry expires (issue #1560). Nothing is cached for it, so the next build fetches it again. Before #1576, `rest` and `graphql` failures printed `warning: fetching source <name>: …` and an unknown type printed `warning: unknown source type …`, and the build went on without the data, and a GraphQL response with `errors` was used as if it were good. A `minor` changeset with a migration note: a build that passed with a failing source now fails.

### Dev Mode Behavior

- **Cache-first** — never refetch unless TTL has expired
- **File changes don't trigger refetches** — only content/template rebuilds
- **Force refetch** — `alloy dev --refetch` or `alloy serve --refetch` bypasses cache TTL and fetches fresh data on startup and on each rebuild that fetches sources (each full rebuild in `alloy dev`). `alloy build --refetch` does the same for a build (issue #1560).
- **Expired TTL** — refetch happens on next rebuild, not proactively

### Combined with Virtual Pages

Fetched data feeds directly into pagination for page generation:

```yaml
---
pagination:
  data: site.data.products
  as: product
permalink: "/products/{{ product.slug }}/"
---
<h1>{{ product.name }}</h1>
<p>{{ product.price }}</p>
```

One template + an external data source → pages generated at build time.

---

## 1h. Static Files and Passthrough

### `static/` Directory Convention

Files in `static/` are copied to the output root as-is, with no processing:

```
static/
├── favicon.ico          → _site/favicon.ico
├── robots.txt           → _site/robots.txt
├── images/
│   └── logo.png         → _site/images/logo.png
└── downloads/
    └── whitepaper.pdf   → _site/downloads/whitepaper.pdf
```

No template rendering, no fingerprinting, no transformation. These are verbatim files.

### Passthrough Copy (Config-Driven)

For files outside the project directory (or inside but in non-standard locations), passthrough mappings copy external directories into the output:

```yaml
# alloy.config.yaml
passthrough:
  # Design system dist files → output
  - from: "../design-system/dist/elements"
    to: "elements"                           # → _site/elements/

  # Fonts from a shared repo
  - from: "../shared-assets/fonts"
    to: "assets/fonts"                       # → _site/assets/fonts/

  # Internal directory passthrough
  - from: "vendor/js"
    to: "js/vendor"                          # → _site/js/vendor/
```

`from` paths are resolved relative to the project root. Absolute paths are also supported.

#### Passthrough Filtering (issue #547)

Passthrough mappings support two filtering mechanisms to control which files are copied:

**1. Glob `from`** — The `from` field accepts glob patterns (`**`, `{a,b}`, `[chars]`) via the `doublestar` library. When `from` contains glob metacharacters, only matching files are copied. The output path preserves directory structure relative to the glob root (the longest static prefix before any metacharacter).

```yaml
passthrough:
  # Copy only .js and .css files from elements/
  - from: "elements/**/*.{js,css}"
    to: "assets/packages/@rhds/elements/elements"
    # elements/rh-button/rh-button.js → _site/assets/.../rh-button/rh-button.js

  # Copy only .woff2 font files
  - from: "../shared-assets/fonts/**/*.woff2"
    to: "assets/fonts"
```

Glob root extraction: `elements/**/*.js` → root = `elements`. Matched files are resolved relative to this root. When `from` has no glob characters, it is treated as a plain directory path (existing behavior).

**2. `exclude` patterns** — An optional `exclude` array of gitignore-style patterns. Files matching any exclude pattern are skipped during copy. Works with both plain-directory and glob `from` values.

```yaml
passthrough:
  # Copy everything except demo HTML and sourcemaps
  - from: "elements"
    to: "assets/packages/@rhds/elements/elements"
    exclude:
      - "*.html"         # any .html file at any depth
      - "demo/"          # entire demo/ directory tree
      - "**/*.map"       # any .map file at any depth (explicit)

  # Glob from + exclude
  - from: "elements/**/*.{js,css}"
    to: "assets/packages/@rhds/elements/elements"
    exclude:
      - "*.min.js"       # skip minified JS
```

**Exclude pattern normalization** (gitignore-style): patterns without `/` match filenames at any depth (internally prepended with `**/`); patterns ending with `/` match entire directory trees (internally appended with `**`); patterns containing `/` (not just trailing) match against the relative path as-is. All matching uses `doublestar.Match`.

| Pattern | Normalized | Matches |
|---------|-----------|---------|
| `*.html` | `**/*.html` | `foo.html`, `sub/bar.html`, `a/b/c.html` |
| `demo/` | `demo/**` | `demo/index.html`, `demo/sub/file.js` |
| `demo/*.html` | `demo/*.html` | `demo/foo.html` (not `demo/sub/bar.html`) |
| `**/*.map` | `**/*.map` | `foo.map`, `sub/bar.map` |

**Passthrough overlap with managed directories:** If a passthrough `from:` path resolves to any of the configured structure directories (`content`, `layouts`, `assets`, `static`, `data`), it is silently ignored — those directories are already processed by the pipeline. This prevents duplicate processing and output conflicts.

### Build vs Dev

**Build mode (`alloy build`):**
- Static and passthrough files are **copied** to `_site/`

**Both dev and serve modes:**
- Static, asset, and passthrough files are **copied** to `_site/` during the initial build
- On file change, the modified file is recopied to `_site/` and a browser reload is triggered
- Passthrough recopy is targeted — only the changed file is recopied to `_site/<to>/<relative-path>`, not the entire directory
- **Transient file handling (issue #782)**: When a file change event fires but the source file no longer exists by the time the debounced copy runs (e.g., atomic-write `.tmp` files), the copy error is silently skipped. The rename target will trigger its own event. This prevents spurious warnings for normal editor save patterns.

**Passthrough file watching** — `WatchDirs()` must include all passthrough `from:` directories from config. Passthrough sources are directory trees — the watcher must recursively watch subdirectories, including subdirectories created after the server starts. Changes to passthrough files are classified as `PassthroughChange` and trigger a targeted file recopy instead of a full pipeline rebuild.

**"Serving at" means that changes are seen (issue #1715).** `alloy dev` and `alloy serve` print `Serving at` once they watch the files, so every change after that line shows. In `alloy dev` it therefore comes after the plugins' `onDevServerStart` hooks. The line still prints when the watcher can't start, with the warning that says so.

A change made while the startup build runs isn't covered: it shows with the next change to that file.

Before #1715, the line came first, and a change in between was missed. A `patch` changeset.

**Waiting for `onDevServerStart` (issue #1721).** `alloy dev` can't go on until that hook ends in a JavaScript plugin, with or without Node, so it prints no address before then. When the hook runs past `plugins.timeout`, `alloy dev` prints a warning right away, at startup and when it loads an edited plugin again. The warning names the plugin's file, the hook and the time limit, and says that `alloy dev` waits for it. A `.wasm` plugin is different: `alloy dev` goes on while its hook still runs, so its warning doesn't say that. Before #1721, nothing showed.

**Folders added while the server runs (issue #1673).** When a folder is copied, moved or renamed in a `static`, `assets` or passthrough folder, the output has what a build of the same files makes, in `alloy dev` and `alloy serve`:

- **A new folder:** its files are copied, and those in its folders. The watcher watches them from then on.
- **A folder moved out or renamed:** the files it had are removed from the output.
- **Conflicts:** each file is checked as if it was added alone. Only a file with a conflict is left out.
- **Excluded folders:** a file is left out when `exclude` names a folder it is in, as in a build. This also goes for an edit to a file in a folder that was there at startup. With a glob in `from`, `exclude` is checked against each file's own path only, in a build too, so that does not change.

The system reports only the folder, not the files that were in it already. Before #1673, Alloy tried to copy the folder as a file. That left an empty file with its name in the output, and none of its files.

A `patch` changeset.

**Site folders that appear while the server runs (issue #1691).** `alloy dev` and `alloy serve` use a folder from the moment it's there, whether or not it was there at startup. That goes for every folder they watch: the `structure.*` folders, and those under `passthrough` and `watch`.

- **A folder created later,** such as a first `data/` or `static/`: its files count as changed, and later edits in it are seen.
- **A folder moved away and back,** as a sync or a branch change can do: the same. The error that a missing `content/` gives in `alloy dev` goes away once it's back.
- **Nothing else changes:** files elsewhere in the project, such as in `_site/` or `.alloy/`, still don't start a rebuild.

Before #1691, only the folders that were there at startup were watched, and only a restart helped. A `patch` changeset.

### Watch Directories (issue #530)

Plugin filters may read files from directories outside the standard content tree (e.g., `elements/rh-*/docs/*.md` for component documentation). These directories are invisible to the file watcher, so changes never trigger rebuilds during `alloy serve`.

The `watch:` config key registers extra directories for pipeline-triggering watches:

```yaml
watch:
  - from: "elements"
    type: content
  - from: "shared-layouts"
    type: layout
  - from: "external-data"
    type: data
```

**Fields:** `from` (required) — directory path relative to project root, glob patterns supported (same rules as passthrough `from`). `type` (required) — one of `content`, `layout`, `data`. Determines the `ChangeType` classification, which controls rebuild scope.

**Behavior:** `WatchDirs()` includes all watch `from:` directories (or glob roots) in the watch list. `ClassifyChange()` maps files under watch directories to `ContentChange`, `LayoutChange`, or `DataChange` based on their declared `type`. All three types map to `RebuildPipeline` via `RebuildScopeForChangeType()` — this is the key difference from passthrough (which triggers `RebuildRecopy`). Watch directories are checked before passthrough directories in `ClassifyChange` — a directory in both `watch:` and `passthrough:` uses the watch classification.

**Validation:** `from` must not be empty. `type` must be one of: `content`, `layout`, `data`. Invalid entries produce a validation error with the array index (e.g., `watch[1].type must be content, layout, or data`). Nonexistent `from` directories are rejected at validation time — fail fast instead of silently watching nothing. Duplicate `from` paths are rejected — ambiguous classification (which type wins?). `from` paths matching base structure directories (`content`, `layouts`, `data`, `assets`, `static`) are rejected — those already have fixed `ChangeType` classification. Trailing slashes in `from` are normalized (stripped), not rejected.

### Pre-Build Validation

Before any content rendering begins, Alloy extracts front matter, assembles the data cascade, and computes every output path to detect conflicts. Front matter extraction is fast (reads only the metadata block, not the body) and the parsed data is reused by Phase 1 — no duplicate reads. This catches path conflicts early, before spending time on Markdown rendering and template execution.

**Sources scanned (issue #1238).** Every source that writes a file into the output directory participates in conflict detection — rendered and copied alike. A source that can produce an output path and is not on this list is a bug, because a collision it causes resolves silently by write order.

| # | Source | Label in the error |
| --- | --- | --- |
| 1 | **Content files** — output paths from content discovery + permalink rules | `content/about.md` (the page's `RelPath`) |
| 2 | **Static files** — walk `static/` | `static/css/styles.css` |
| 3 | **Asset files** — walk `assets/` | `assets/css/styles.css` |
| 4 | **Passthrough mappings** — walk each resolved `from`, apply the `to` prefix | `passthrough "vendor-css" → "css"` |
| 5 | **Content-colocated files** — non-content files discovered under `content/` and copied verbatim | `content/css/styles.css (colocated)` |
| 6 | **Auto-generated files** — sitemap.xml, when `sitemap.enabled` | `sitemap.xml (generated)` |
| 7 | **Aliases** — additional output paths from front matter `aliases` | `content/old.md (alias)` |
| 8 | **Pagination** — virtual page output paths from pagination rules | the virtual page's `RelPath` |
| 9 | **Taxonomy pages** — auto-generated taxonomy index and term pages | `taxonomy:tags/golang` |
| 10 | **Per-format outputs** — non-HTML outputs from `page.Outputs`, feeds included (`outputs: ["html", "xml"]`) | `content/about.md (json)` |
| 11 | **Plugin `addOutputs`** — paths registered from `onBeforeValidation` | the plugin-supplied source label |

Sources 3 and 5 were absent from this list before issue #1238 and were never fed to the detector; 2 and 4 were specified but also never fed. All four are file-copy sources, which is why the gap produced silent overwrites rather than visible errors.

**The scanned set must equal the set that would actually be copied.** Passthrough `exclude` patterns and glob `from` resolution are applied *before* an entry is recorded, so a file excluded by pattern is never reported as conflicting. Recording a path that would not have been written is as much a defect as missing one that would.

**Conflict detection:**

If two or more sources target the same output path, the build fails immediately with a clear error:

```
[alloy] ERROR Output path conflict detected:
        _site/elements/button.js is claimed by:
          1. static/elements/button.js
          2. passthrough "../design-system/dist/elements" → "elements"
        
        Resolve by renaming one source or adjusting the passthrough "to" path.
        Build aborted.
```

**Priority rules (no implicit wins):**
- Conflicts are always errors. There is no priority system where one source silently overwrites another.
- The user must resolve conflicts explicitly — rename the file, change the passthrough `to` path, or remove one source.
- **This holds for every output type**, not just HTML — CSS, images, JSON, anything. A collision between two copied files is the same error as a collision between two rendered pages.
- **There is no layering between copy sources** (issue #1238). The de-facto order the implementation produced — `static/` → `assets/` → passthrough → content-colocated, last writer wins — is removed, not documented. `static/css/styles.css` does not override `assets/css/styles.css`; the two together are an error.
- **Directory overlap is not a conflict.** Only identical output paths are. `static/css/styles.css` and a passthrough writing `css/vendor.css` share a directory and coexist correctly; this must keep working.

**Error reporting.** All conflicts are reported, not just the first, and every source claiming a path is listed, not just the first two — a user fixing one collision at a time cannot see how many remain. Detection runs before the output directory is cleaned, so a validation failure leaves the previous build's output intact (issue #1255). That promise is bounded and the boundary is stated deliberately: it covers validation failures, not failures after them. See "Output cleaning order" below.

**Migration note.** This is a behavior change users will notice: a site that builds today can start failing. That is the intent — the failures it surfaces are collisions that were already silently losing a file, including the case where a content-colocated `about/index.html` replaces the page rendered from `about.md` while the build reports success. Sites relying on the undocumented last-writer-wins order must rename a source or adjust a passthrough `to` path.

**Dev mode (issue #1238).** Conflict detection is not build-only. `alloy dev` and `alloy serve` must detect a collision introduced mid-session — the case where a user adds a file that collides with an existing output while the server is running:
- The initial dev build goes through `Build()` and is covered by the rules above.
- A watcher recopy (static, asset, or passthrough change) must not write a file that would collide with an existing claim. The conflict surfaces in the browser error overlay, the same channel used for render errors, and the colliding write is skipped rather than performed.
- An incremental rebuild must re-check the claims it changes. `BuildIncremental` does not copy static, asset, or passthrough files — the watcher does — so the two paths together must cover the whole claim set.
- A conflict in dev is not fatal to the server. The overlay shows it, the offending write is skipped, and clearing the conflict clears the overlay on the next rebuild.
- In `alloy serve`, a conflict is fatal, as it is in `alloy build`: the server prints it and exits 1 (see "Error Handling → `alloy serve`").
- **Recopy conflicts are judged when the batch settles (issue #1339).** The watcher hands the server a batch of changes in the order they happened. A conflict counts only if it is still there once the whole batch is applied, as a build of the final files would see it. A copy that was blocked by a claim freed later in the same batch (for example, `assets/site.css` created just before `static/site.css` is deleted) is retried and written. A conflict whose source file no longer exists at the end of the batch (created and deleted in the same batch) is dropped, even if another source still owns the path: nothing is left to copy. Only conflicts that remain stop `alloy serve` or show in the `alloy dev` overlay. This rule covers one batch; for later ones, see the next point.
- **A conflict that a later change resolves (issue #1674).** After each batch, the `alloy dev` overlay shows the copy conflicts that are still there, from this batch and from earlier ones. Deleting the file that caused a conflict removes that one, without a rebuild. The others stay. Before #1674, a conflict stayed until the next rebuild, or until another conflict replaced it. A `patch` changeset.
- **A page's address after a conflict (issue #1758).** When page A takes page B's address with an alias or a permalink, one of them is written there. Once A is fixed or deleted, the next rebuild writes B at its address again, and B's broken links count again. It renders only the pages that were in the conflict, not the whole site. Before #1758, A stayed at B's address until B was edited. A `patch` changeset.

- **A blocked file when a folder can't be read (issue #1769).** When a rebuild in `alloy dev` can't read every folder it copies from, it can't tell which paths are free. A copy that's blocked then stays blocked, and the page stays as it is, until a rebuild can read them all. No changeset: the bug came with #1674, which isn't released.

- **A copied file's address after a conflict (issue #1783).** When a page takes the address of a file from `static/`, `assets/` or a passthrough entry, `alloy dev` reports the conflict and writes the page there. Once the page moves or is deleted, that rebuild copies the file to its address again. It copies only the files that were in the conflict. Before #1783, the page's HTML stayed there until a restart. A `patch` changeset.

**Lifecycle hooks:**

Two plugin hooks surround the validation pass:

- **`onBeforeValidation`** — Plugins can register additional output paths (e.g., a plugin that generates a `_headers` file or `_redirects` file for Netlify). Payload: `{ outputPaths: ["about/index.html", "blog/index.html", ...] }` — array of all computed output file paths. Return: `{ addOutputs: { "_redirects": "plugin:netlify-redirects" } }` — map of output-file-path → source-label. Added paths feed into conflict detection. Runs immediately before `DetectConflicts()` (after output path computation, after `onPagesReady`, after taxonomy collection and pagination). Return without `addOutputs` key is a no-op (observation only). Unrecognized return keys produce an error. `addOutputs` value must be a map — non-map produces an error. This hook is additive only — plugins cannot remove or modify existing output paths. A path is relative to the output folder: `feed.json`, `./feed.json` and `/feed.json` are the same file, in the conflict check, the broken link check and `onAfterValidation`'s `outputPaths` (issue #1729).
- **`onAfterValidation`** — Plugins receive the validated output manifest and the site data cascade. Payload: `{ outputPaths: ["about/index.html", ...], cascade: { ...site data... } }`. `outputPaths` is read-only (includes plugin-added paths from `onBeforeValidation`). `cascade` is mutable — changes are applied back to site data. Return: `{ cascade: { ...modified data... } }` — merged into `siteData`. Changes to `outputPaths` in the return are ignored. Return without `cascade` key is a no-op (observation only). Unrecognized return keys produce an error (even alongside recognized keys like `cascade`). Fires immediately after conflict detection passes. This is the point where plugins can inspect what pages will be built, inject data into the cascade for templates, compute derived values, or validate the merged dataset. The cascade is trustworthy here — validation has passed, all pages are confirmed valid.

```javascript
// Plugin registering additional output paths before conflict detection
alloy.hook("onBeforeValidation", {}, (payload) => {
  // payload.outputPaths contains all computed output file paths
  return {
    addOutputs: {
      "_redirects": "plugin:netlify-redirects",
      "_headers": "plugin:netlify-headers"
    }
  };
});

// Plugin inspecting the validated manifest and injecting cascade data
alloy.hook("onAfterValidation", {}, (payload) => {
  // payload.outputPaths is read-only — all validated output paths
  // payload.cascade is the site data object — mutable
  payload.cascade.buildTimestamp = new Date().toISOString();
  payload.cascade.totalOutputs = payload.outputPaths.length;
  return payload;  // cascade changes are applied back to siteData
});
```

---

## 1i. i18n / Multilingual

### Opt-In

The entire i18n system is activated by the presence of a `languages` key in config. No `languages` key = single language site, zero overhead, none of this applies.

### Config

```yaml
languages:
  en:
    title: "My Site"
    weight: 1                        # Default language (lowest weight)
    strings:                         # Optional — layout UI chrome
      read_more: "Read more"
      posted_on: "Posted on"
  fr:
    title: "Mon Site"
    weight: 2
    strings:
      read_more: "Lire la suite"
      posted_on: "Publié le"
```

`strings` is optional. You can declare languages for content routing and output paths without using the strings map at all. If your layouts are language-neutral or you handle translations another way, omit it.

**Languages with the same weight (issue #1671).** They come in the order of their codes: `de`, `en`, `fr`. A language without `weight` has weight 0. So `page.translations` has the same order in every build. Before #1671, the order was random. A `patch` changeset.

**A language with no settings (issue #1656).** Every setting is optional, so `fr:` with nothing after it means the same as `fr: {}`: the language's pages build under `/fr/`, with the site's title. Before #1656, it crashed the build. A `patch` changeset.

### Content Structure

Each language gets its own top-level directory under `content/`:

```
content/
├── en/
│   ├── _data.yaml              # English directory data (cascades down)
│   ├── blog/
│   │   └── my-post.md          # Written in English
│   └── about.md
└── fr/
    ├── _data.yaml              # French directory data
    ├── blog/
    │   └── my-post.md          # Written in French
    └── about.md
```

Content pages own their own content — they're written in their language. They don't use translation lookups.

**Files next to pages (issue #1655).** A file that isn't content goes where its language's pages go, under the same name. With `en` as the root language, `content/en/blog/pic.png` is copied to `/blog/pic.png`, and `content/fr/blog/pic.png` to `/fr/blog/pic.png`. A language without `root` has its prefix there too: `/en/blog/pic.png`. Error messages name the file where it is: `content/en/blog/pic.png`.

- As for pages, only the languages' folders count: a file in `content/` itself, outside them, isn't copied.
- Before #1655, Alloy looked for the file in `content/` without the language, so the build stopped with "no such file or directory", or copied another file with the same name.

A `patch` changeset.

### Output

Each language outputs under its own prefix:

```
_site/
├── en/
│   ├── blog/my-post/index.html
│   └── about/index.html
└── fr/
    ├── blog/my-post/index.html
    └── about/index.html
```

The default language (lowest `weight`) can optionally output at the root instead of under its prefix:

```yaml
languages:
  en:
    title: "My Site"
    weight: 1
    root: true                   # Output at _site/ instead of _site/en/
```

With `root: true`, English pages output at `_site/about/index.html` while French pages output at `_site/fr/about/index.html`.

**One language with `root: true` (issue #1624).** A site can have only one language, for example before its translations are ready. When that language has `root: true`, it works as the root language of a site with several does: `content/en/about.md` builds to `/about/`, and `page.lang`, `site.language` and folder collections are filled in. Adding a second language later doesn't move any page.

- **Pages in `content/` itself:** such a site can also have no folder for its language. Then `content/` holds its pages, and it builds as a site without `languages` does, as before.
- **With `content/en/`,** only that folder's pages are built, as on a site with several languages.

Before #1624, a site with one root language was always built as if it had no `languages`. `content/en/about.md` went to `/en/about/`, there was no home page at `/`, and `page.lang`, `site.language` and folder collections were empty.

A `minor` changeset with a migration note, since URLs change: `/en/about/` becomes `/about/`. To keep the old URLs, remove `languages`: the site was built as if it wasn't there. Removing only `root: true` isn't enough, since it moves the tag pages, a `404.html` and every page with its own `permalink` under `/en/`. Pages outside the language's folder aren't built anymore, so move them into it.

A file next to a page moves with it: `content/en/blog/pic.png` goes to `/blog/pic.png` (see "Files next to pages (issue #1655)").

### Data Cascade Integration

When building for a specific language, the active language's config block populates `site.language`:

- `site.title` → overridden by `languages.{lang}.title`
- `site.language.strings` → the active language's `strings` map
- `site.language.code` → the language key (`"en"`, `"fr"`)

**Language-specific `_data.yaml` cascade (issue #914)**: Each language's content tree has its own `_data.yaml` cascade — `content/en/blog/_data.yaml` and `content/fr/blog/_data.yaml` are independent entries. `LoadDirectoryCascade` loads the entire `content/` tree, so cascade keys include the language prefix (e.g., `content/es/blog/`). The pipeline must use the full language-prefixed `RelPath` (e.g., `es/blog/my-post.md`) when looking up cascade data via `FindCascadeData`, even though permalink resolution uses the stripped `RelPath` (e.g., `blog/my-post.md`) to avoid URL doubling. This applies to permalink patterns, layouts, and any other cascade data in language-specific `_data.yaml` files.

**One page per item (issue #1658).** With `perPage: 1` and a `permalink` template, each page gets its language's prefix, as every other permalink does: `permalink: "/team/{{ member.slug }}/"` in `content/fr/team.md` gives `/fr/team/a/`. So do `pagination.first`, `previousPage` and `nextPage`. A root language has no prefix, so its URLs don't change.

A page that a plugin adds keeps its URLs as the plugin wrote them, with no prefix added.

Before #1658, the prefix was missing, and the same page in two languages stopped the build with a path conflict.

A `minor` changeset with a migration note, since URLs change: `/team/a/` becomes `/fr/team/a/`. A permalink that has the prefix written in it, such as `/fr/team/{{ member.slug }}/`, gets it twice, so remove it there.

This happens at step 7 (data cascade assembly). By the time templates render, language data is in the context like any other site data. No special translation layer — just a map lookup.

### Layouts — Shared, Not Duplicated

Layouts are shared across all languages. One `layouts/` directory serves all languages. The `strings` map handles UI chrome:

```liquid
<!-- layouts/post.liquid -->
<article>
  <h1>{{ page.title }}</h1>
  <p>{{ site.language.strings.posted_on }} {{ page.date | date: "%B %d, %Y" }}</p>
  {{ page.content }}
  <a href="{{ page.next.url }}">{{ site.language.strings.read_more }}</a>
</article>
```

Templates read a translated string as `{{ site.language.strings.read_more }}`.

### Translation Linking

Pages are matched across languages by their relative path within the language tree. `content/en/about.md` and `content/fr/about.md` are the same page in different languages — no explicit front matter linking needed.

Templates can access a page's translations:

```liquid
{% for translation in page.translations %}
  <a href="{{ translation.url }}" hreflang="{{ translation.lang }}">
    {{ translation.lang }}
  </a>
{% endfor %}
```

`page.translations` is an array of the same page in other languages, matched by relative path. Each entry has `url`, `lang`, and `title`. If no counterpart exists in a language, that language is absent from the array.

**Paginated pages (issue #1657).** A page made by pagination is matched by its page number too: page 2 with page 2. So `page.translations` has at most one entry per language, and never one in the page's own language.

- A language that has no page with that number is left out.
- A page without pagination counts as page 1.
- Pages made per item, with their own permalinks, are matched by number as well. So the items need the same order in each language.

Before #1657, each page listed the source's other pages, in its own language, and every page of the other languages. A `patch` changeset.

### Build Behavior

The build iterates over declared languages. Each language is effectively a normal build with:
- A different content tree (`content/{lang}/`)
- A different `site.language` value in the data cascade
- A different output prefix (`_site/{lang}/`)

Same pipeline, same stages, just different data input. Languages can build in parallel — they're independent content trees with shared layouts.

### Collections and Taxonomies

Collections and taxonomies are per-language. `collections.blog` for the English build contains only English blog posts. Taxonomy pages (`/en/tags/javascript/`, `/fr/tags/javascript/`) are generated per-language from each language's content.

### External Data Sources

For sites with translated content in a CMS or database, the existing `sources` + pagination system handles it. A source plugin fetches content for each language, and virtual pages are generated per-language. No special i18n fetcher needed — the `languages` config provides the language context, and the plugin uses it.

---

## 2. Build Pipeline

### Stages (in order)

**Phase 0 — Pre-Build Validation**

1. **Config Load** — Parse `alloy.config.yaml`, merge CLI flags
2. **Content Discovery** — Walk `content/` dir, collect all source files
3. **Front Matter Extraction** — Parse YAML/TOML/JSON front matter from each content file (fast: reads front matter only, not body). Files without front matter delimiters are a build error.
4. **Data Cascade Assembly** — Load `data/` globals, `_data.yaml` per-directory, merge with front matter per-file in defined order. This data is reused by Phase 1 — no duplicate reads.
5. **Output Path Computation** — Compute all output paths from content (using permalink patterns + front matter data), static, passthrough, auto-generated files, aliases, taxonomy pages, and pagination
6. **Plugin Hook: `onBeforeValidation`** — Fires immediately before conflict detection with `{ outputPaths: [...] }` — array of all computed output file paths (pages, aliases, taxonomy pages, output format variants). Plugins can return `{ addOutputs: { "path": "source" } }` to register additional output paths (e.g., Netlify `_redirects`). Added paths feed into conflict detection. Return without `addOutputs` is a no-op (observation only).
7. **Conflict Detection** — Check for duplicate output paths across all sources, including taxonomy page URLs for render-enabled taxonomies (issue #695; taxonomies with `render: false` are excluded — they build collection data but generate no output pages) and plugin-added output paths from `onBeforeValidation`. Fail fast with clear error if conflicts found. **Must run before content rendering** (issue #690) — all inputs (`page.URL`, `page.Aliases`, `page.Outputs`, taxonomy index/term URLs) are finalized after `onPagesReady` and taxonomy collection, so conflicts can be caught in milliseconds instead of after 10+ seconds of rendering on large sites. If a conflict is detected, the build fails immediately — no rendering work is performed.
8. **Plugin Hook: `onAfterValidation`** — Fires immediately after conflict detection passes with `{ outputPaths: [...], cascade: { ...siteData... } }`. `outputPaths` is read-only (includes plugin-added paths from step 6). `cascade` is the site data object — mutable. Return `{ cascade: { ...modified... } }` to inject data into site data for templates. Changes to `outputPaths` in the return are ignored. Return without `cascade` is a no-op (observation only).

**Phase 1a — Per-Batch Processing (runs once per language batch)**

Each language batch is processed independently. The following steps run inside `applyBatchContext()` per batch.

9. **Plugin Hook: `onPagesReady`** — Plugins can inject virtual pages with front matter (including taxonomy terms) before taxonomy collection. Fires once per language batch after data cascade is applied. Payload: `{ pages, siteData }` object — `pages` is the array of discovered pages with cascaded front matter, `siteData` is the site data object. Return value: same shape with additional virtual pages appended to `pages`. Virtual pages require `path` and `url`; optional `frontMatter` (with taxonomy terms like `tags`) and `content` (raw markdown — will be rendered in Phase 1b). No `html` field — content has not been rendered yet. Injected pages flow through the full remaining pipeline: taxonomy collection, content rendering, layout rendering, and output. This is Alloy's equivalent of Hugo's content adapters — a dedicated early-pipeline mechanism for data→pages conversion that runs before taxonomy indexing. Unlike `onContentLoaded` (which fires after content rendering), pages injected here participate in taxonomy collections. Per-batch firing avoids the language routing problem described in #521.
10. **Taxonomy Collection** — Build taxonomy maps from page front matter (including virtual pages injected by `onPagesReady`).
11. **Pagination** — Expand pagination templates.

**Phase 1b — Content Rendering (Liquid + Markdown → Intermediate HTML)**

Data cascade and front matter are already assembled from Phase 0; taxonomy data is available from Phase 1a.

12. **Content Transformation** — Markdown → HTML (via goldmark with template tag auto-detection), raw HTML passthrough. `{{ }}` and `{% %}` patterns survive goldmark automatically.
13. **Plugin Hook: `onContentTransformed`** — Plugins can modify rendered content and TOC. Fires once per page with a page-scoped object payload: `{ html, toc, path, url, frontMatter }` (see Lifecycle Events in §5 for payload contract). Only `html`, `toc`, and `addDependencies` in the return are applied back — `frontMatter`, `url`, and `path` are read-only context for conditional processing (consistent with `onPageRendered` and `onFormatRendered` — issue #1201). **This hook fires after Markdown→HTML but before layout rendering in all modes** — single-language and i18n pipelines must fire at the same stage. The i18n pipeline must not defer this hook to after layout rendering or taxonomy generation.
14. **Plugin Hook: `onContentLoaded`** — Plugins can modify `frontMatter` and `html` on existing pages after content rendering. Fires once with the full pages array. Other fields (`content`, `path`, `url`) are present for inspection but mutations are not applied back. Cannot inject virtual pages — return array must be same length and same order as input (use `onPagesReady` for injection).
15. **Template Resolution** — Match each content file to its layout (lookup order)
16. **Content Template Rendering** — Content body is rendered through the template engine with page data + site data context, producing an HTML string.
17. **Layout Rendering** — The rendered content HTML is injected into the resolved layout as `{{ content }}`, then the layout is rendered. Content and layout have isolated scopes — variables defined in content do not leak into layout or vice versa.
18. **Plugin Hook: `onPageRendered`** — Plugins can post-process intermediate page HTML. Fires once per page **only when the page has HTML output** — i.e., `page.Outputs` is nil/empty (defaults to `["html"]`) or contains `"html"` (issue #1102). Pages with only non-HTML outputs (e.g., `outputs: ["json"]`) are excluded. Payload: `{ html, frontMatter, url, path }` (see Lifecycle Events in §5 for payload contract). Only `html` in the return is applied back — other fields are read-only context for conditional processing (issue #1095).
19. **Plugin Hook: `onFormatRendered`** — Fires once per non-HTML format body (issue #1102). For pages with `outputs: ["html", "json"]`, fires once with format `"json"`. For pages with `outputs: ["html", "json", "xml"]`, fires twice — once for `"json"`, once for `"xml"`. For pages with only non-HTML outputs (e.g., `outputs: ["json"]`), fires once with the page's rendered body as content and the output format string. Does not fire for HTML-only pages (default). Payload: `{ format, content, url, path, frontMatter }`. Only `content` in the return is applied back — `format`, `url`, `path`, and `frontMatter` are read-only context. See Lifecycle Events in §5 for full payload contract.

**Phase 2 — SSR Transform (opt-in, only runs if `ssr:` is configured)**

Skipped entirely unless the project has an `ssr:` block in config. Without it, Phase 1b output is the final HTML — Web Components render client-side only.

20. **Component tracking** — Scan each page's intermediate HTML for custom element tags (anything with a hyphen). Record which pages use which components for cache invalidation.
21. **Per-page SSR** — For each page containing custom elements, pipe the full intermediate HTML to the configured `ssr.command` via stdin. The command reads stdin, transforms the HTML, and writes the result to stdout with Declarative Shadow DOM.

**Phase 3 — Output**

22. **Asset Copy** — Copy `assets/` files to `_site/`, trigger `onAssetProcess` plugin hooks
23. **Static + Passthrough** — Copy static files and passthrough mappings to `_site/`
24. **Output Writing** — Write all final HTML + assets to `_site/`
25. **Plugin Hook: `onBuildComplete`** — Final notification

### Parallelism

Each phase must complete before the next begins, but work within each phase is parallelized:

- **Per-file stages** (content discovery, front matter extraction, data cascade assembly, Markdown transformation, template rendering) run concurrently using a `runtime.NumCPU()` worker pool
- **Templates** are parsed once at startup and reused across all pages (liquidgo's parse-once/render-many model)
- **Phase 0 internal concurrency**: after config loads, content discovery, static file walk, passthrough directory walk, and auto-generated file paths all run concurrently. Front matter extraction and data cascade assembly run after content discovery completes. Content-dependent path computation (permalinks, aliases, pagination, taxonomy pages) waits on data cascade assembly. Validation hooks and conflict detection run sequentially after that.
- **Asset and static copy** runs as its own stage during Phase 3 (output), after all content rendering and hooks complete — not overlapping with other pipeline stages (#507). File copies within the stage use a bounded worker pool of `runtime.NumCPU()` goroutines (#511): walk the source directory, create directories synchronously, dispatch file copies to the pool via a semaphore channel. First error cancels remaining work. Running the copy stage in the background alongside rendering was attempted (#492, #501) but caused I/O contention — 31% build regression on a 431-page site (#507).
- **Plugin hooks** are synchronous barriers — all pages batch through each hook before proceeding to the next stage. This keeps the Go pipeline in control and bounds plugin latency.

### Error Handling

Errors are treated differently depending on the mode. The core principle: **`alloy build` never produces partial output. `alloy dev` keeps running and shows errors clearly.**

**`alloy build` (production) — fail fast, fail completely:**

- **Any page failure aborts the entire build.** If 1 out of 1,000 pages fails to render, no output is written. A partial deploy could publish assets, layouts, or pages that depend on the failed page being present.
- **Plugin error or crash aborts the build.** A hook returning an error and a plugin crash (process exit, panic, unhandled exception) are treated identically — both are fatal. The build stops immediately. The only non-fatal plugin failure is a **timeout**: a timed-out hook produces a warning, discards its modifications, and continues with the pre-hook payload.
- **A plugin that fails to load fails the build (issue #1468).** Whatever the reason: Node isn't installed for a Node plugin, the file has a syntax error or fails to import, or a `.wasm` file isn't WebAssembly or fails to instantiate. The error names the file and says why. Before #1468, Alloy logged a warning, skipped the plugin and built anyway with exit 0, so the site shipped without what the plugin does: a hook was skipped silently, and only a template using the plugin's filters failed.
  - **A file that isn't a plugin is skipped with a warning naming it, as before.** That's a helper another plugin imports: a `.js` or `.ts` file directly in `plugins/` with no default export, or a `.wasm` file that is valid WebAssembly with no `alloc` export, even one that can't instantiate. Files in subfolders of `plugins/` are never loaded.
  - **The JavaScript engine decides what a default export is, not a text match.** `export default` in a comment or a string doesn't count; `export  default` with any whitespace, or across lines, does, and so does `export { plugin as default }`. A `.js` or `.ts` file that doesn't parse can't be told apart from a plugin, so it fails the build. A default export that isn't a function (`export default {}`, `export default 42`, `export default undefined`) is a broken plugin, not a helper: only a file with no default export at all is a helper. A helper that runs on QuickJS and imports anything (`import fs from "node:fs"`) can't be evaluated, since QuickJS can't resolve imports, so it fails the build too; the same helper marked `export const runtime = "node"` only warns. Helpers belong in a subfolder of `plugins/`.
  - **An unreadable plugins folder fails the build too (issue #1487).** When `plugins/` exists but can't be read (it's a file, a symlink loop, or has no read permission), the build fails in `alloy build`, `alloy serve` and `alloy dev` alike, and the error names the folder and the reason. A plugins folder that doesn't exist is fine: the site has no plugins. Before #1487, Alloy warned and built without the plugins. Tests: `test/integration/plugins_folder_unreadable_test.go`.
- **Plugin filter or shortcode call error during rendering aborts the build (issue #1224).** When a template invokes a plugin-registered filter or shortcode and the call returns an error (JS throw, WASM trap, Node error), the error must propagate as a render failure for the page — no silent fallback to original input (filters) or empty string (shortcodes). This applies to all plugin tiers (QuickJS, WASM, Node). The error message must include the filter/shortcode name and the page path. Silent passthrough on filter errors is the most dangerous failure mode — code that loads fine, compiles, and silently does nothing, producing incorrect output with no warning.
- **External data source unreachable aborts the build.** Even if stale cached data exists, the build fails. The user may be deploying specifically to pick up new data — serving stale content silently could publish an incomplete or inconsistent site.
- **Error output includes:** file path, line number (when available), error message, and the pipeline stage where the failure occurred. For template errors, include the relevant source snippet.

```
[alloy] ERROR content/blog/my-post.md:14
        Unknown filter "formattDate" — did you mean "formatDate"?
        Stage: template rendering
        Build aborted. No output written.
```

**`alloy serve` (production preview) — fail like `alloy build`:**

- **Any error that fails `alloy build` stops `alloy serve` with exit code 1.** That covers the startup build, a rebuild after a file change, and an output path conflict found while recopying a changed static, asset or passthrough file (issue #1238). The server prints the error, removes its lockfile, stops listening, and exits. It never keeps serving after a failed build, because the build has already emptied `_site` (see "Output cleaning order"), so every page would be a 404.
- **A plugin that fails to load stops it too (issue #1468),** at startup or after an edit to a plugin file.
- **A rebuild that succeeds keeps the server running,** as before.
- Before this change, a failed rebuild left `alloy serve` running over an emptied `_site`, with the error shown only in the terminal, and a conflict was only logged as a warning.

**`alloy dev` (development) — keep running, show errors:**

- **Page render failure does not stop the server.** The failed page shows an error overlay in the browser (file path, line number, code snippet). Other pages continue to serve normally. The error clears on the next successful rebuild.
- **`alloy dev` never reports success while the site is incomplete (issue #1316).** A full rebuild empties `_site` before it renders (see "Output cleaning order"), so when one fails, most of the site is gone.
  - **The next rebuild after a failed full build is also a full one,** whatever changed. That includes the startup build: if it fails, the first rebuild is full. A success therefore means the whole site, static files and `sitemap.xml` included, was rebuilt. Before #1316, the next edit ran an incremental rebuild that rendered only the changed pages. It reported `rebuild complete` and cleared the overlay while everything else still returned 404.
  - **The overlay state is safe for concurrent use.** The watcher sets and clears errors while HTTP requests read them.
  - **While a build error is active, a 404 response is an HTML page with the error overlay and the live-reload script.** The status stays 404. Before #1316, the browser showed a bare "404 page not found" with no error, and the page didn't reload once the error was fixed. With no active error, and always in `alloy serve`, the 404 is unchanged.
  - Not done: building into a temporary folder and swapping it in on success. That would keep the last good site up, but costs a second copy of the output on every full rebuild.
- **Plugin error or crash stops the server.** A hook returning an error and a plugin crash are treated identically — both stop the server. Plugins are foundational — if a plugin returns an error from a hook, or crashes during execution, the server exits with diagnostic info (plugin name, error, stack trace where available). The user must fix the plugin and restart. The only non-fatal plugin failure is a **timeout**: a timed-out hook produces a warning and continues with the pre-hook payload.
- **A plugin that fails to load shows in the error overlay (issue #1468).** The build fails as in `alloy build`, but `alloy dev` keeps running and shows the error, naming the file. Saving the plugin file runs a full rebuild, which loads it again, and the overlay clears once it loads.
- **Plugin filter or shortcode call error shows error overlay (issue #1224).** Same as any page render failure — the error overlay displays the filter/shortcode name, page path, and error message. Other pages continue to serve. The error propagation mechanism is the same as in build mode (filter/shortcode errors surface as render errors), but the handling differs: page-level errors are contained rather than aborting the server.
- **An external data source that fails shows in the error overlay (issue #1576).** The build fails as in `alloy build`, but `alloy dev` keeps running and shows the error, naming the source. The next rebuild is a full one, which fetches the source again, and the overlay clears once it succeeds. Expired cached data isn't used instead.

```
[alloy] ERROR Plugin "word-count.js" crashed: TypeError: Cannot read property 'split' of undefined
        at wordCount (plugins/word-count.js:3:22)
        Server stopped.
```

### Structured build errors (issue #1542)

A build error keeps what's known about the failure as it goes up the pipeline, instead of being flattened into a string. It holds:

- **`file`**: the file that failed, from the project root with forward slashes: a layout, a content file, a data file or a plugin.
- **`line`**: the line in that file, where it's known. A content file's line counts from the top of the file, front matter included. A YAML error's line comes from the YAML parser, offset by the front matter's opening `---`.
- **`page`**: the page being built, by its source file, where there is one. A layout that fails names the page it was rendering.
- **`markup`**: the failing line as written, read from `file` at `line` and trimmed. Render errors get it too, so no change to the Liquid fork is needed for it.
- **`stage`**: `config` (the config file, with it as `file`), `content` (front matter and content discovery), `data` (data files), `hook` (a plugin hook, which also sets **`hook`**, such as `onPagesReady`) or `render` (templates, filters and shortcodes).
- **`message`**: the error's message, exactly as today. The type wraps with `%w` / `Unwrap`, so `err.Error()` doesn't change, and scripts and tests that match on it keep working.

**First, it covers:** Liquid syntax and render errors in layouts and content, filter and shortcode errors (`PluginCallError`), front matter and data file parse errors, and plugin hook errors.

**A build still stops at its first error,** as today.

**In the terminal,** `alloy build`, `alloy serve` and `alloy dev` print the message as before, then what's known on its own lines:

```
Error: rendering layout /site/layouts/post.liquid: liquid render error in /site/layouts/post.liquid: Liquid error: divided by 0
  file:   layouts/post.liquid:12
  page:   content/blog/hello.md
  markup: {{ page.views | divided_by: 0 }}
```

**In `alloy dev`'s overlay,** `BuildError` gets `FilePath`, `Line` and `Snippet` from the error, and the overlay also names the page.

**For tools,** Alloy writes `.alloy/build-errors.json` after every build and every `alloy dev` rebuild, through a temporary file and a rename:

```json
{
  "version": 1,
  "errors": [
    { "stage": "render", "message": "…", "file": "layouts/post.liquid", "line": 12, "page": "content/blog/hello.md", "markup": "{{ page.views | divided_by: 0 }}" }
  ]
}
```

An empty `errors` list means the build passed. So a config error, which stops `alloy build` before the pipeline, is written too: the config file can't be parsed, or a value in it is invalid. With no config file there's no project to write to, so nothing is written. It's a list so it can hold more later, such as #1543's data provenance; today it has at most one error. Fields that aren't known are left out. The format is stable, like `.alloy/page-manifest.json` (issue #1557).

Docs: the error output and `.alloy/build-errors.json` in the CLI docs, and a row in the `.alloy/` table. A `minor` changeset.

### Incremental Builds — Dev Mode Only

Incremental builds are exclusive to `alloy dev` (dev mode). `alloy build` and `alloy serve` always do a **full clean rebuild** — every page is rendered, every file is written. This ensures CI/CD and production preview produce deterministic, complete output.

#### Rebuilds on a multilingual site (issues #1625, #1823)

**With `languages` in the config, an edit in `alloy dev` rebuilds the site as it does with one language.** The same edits give an incremental rebuild or a full one, and the same rules say which pages an incremental rebuild renders: a page's text, front matter, layouts, `_data.yaml`, data files, dependencies, conflicts and content hooks. An incremental rebuild keeps the loaded plugins and the fetched sources, and a broken data file doesn't fail it (issue #1608).

**The result is what `alloy build` makes from the same files (issue #1625):** each page at its language's URL, with its `page.lang`, `site.language`, `page.translations` and its own language's collections and taxonomies, and the same `.alloy/page-manifest.json`. Before #1625, a rebuild wrote `content/en/about.md` to `/en/about/` though `en` was the root language, wrote a French post over the English one when a `_data.yaml` set the permalink, and left `page.lang` empty.

**A page's translations are rendered with it** when its front matter or its folder's `_data.yaml` changes, and when it's added or deleted. A translation can show the page's title and link to its address. New text in a page doesn't render its translations. They're also rendered when a data file that the page paginates changes, since that can move, add or drop its pages, and on the next rebuild after the page expires.

**Why not a full rebuild each time.** #1625 did that, and #1823 takes it back. Server-side rendering is usually a plugin's `onPageRendered` hook, which runs on every page a rebuild renders. With 100 pages in each of two languages, one edit ran it on all 200 pages; with one language it runs on one. On a large site with components, that's many seconds after each save.

This needs #1824 and #1825 below: full rebuilds hid both bugs on these sites.

#### Pagination from a `_data.yaml` in alloy dev (issue #1833)

**After every edit to a data file, `alloy dev` renders the pages that paginate it,** whether their `pagination` is in their own front matter or in a `_data.yaml`. Before, those with it in a `_data.yaml` showed only the first edit after a start.

A `patch` changeset.

#### A page's old address goes away (issue #1824)

**When a page moves or is deleted, an incremental rebuild deletes the files it had in the output folder:** the page, its other formats and its aliases, and a folder this leaves empty. That goes for every site, with `languages` or not. A file that another page, a copied file or a plugin claims now stays. When the output paths of the whole site aren't known, nothing is deleted, and a later rebuild does it. Before, the old address worked until a restart, though `alloy build` doesn't write it.

That goes with `build.clean: false` too: only files that Alloy wrote for a page since `alloy dev` started are deleted, as for taxonomy pages. A format that the page lists but Alloy doesn't write, such as `json` on a page with `layout: false`, isn't one of them.

A page whose address only changes case, such as `/Case/` to `/case/`, keeps its file on a disk that ignores case, where both are one file. That goes for a copied file that becomes a page, too. Two spellings of one path, such as `/docs//report.html` and `/docs/report.html`, are one file as well.

A rebuild that fails while it writes files has deleted some by then. So the next rebuild is a full one.

`sitemap.xml` still changes only in a full build.

A `patch` changeset.

#### Taxonomy pages after a layout edit (issue #1830)

**After an edit to a taxonomy's layout, `alloy dev` renders the taxonomy pages, and no other page** unless it uses that layout too. After an edit to a partial, or a layout that no page is known to use, every page is rendered, as before, and the taxonomy pages too. With `languages`, that goes for the taxonomy pages of every language.

Before, the taxonomy pages kept the old layout, and every other page was rendered instead: Alloy didn't record the layout as used, so it counted as a partial.

A limit, for a page's layout too: when other layouts also include the file as a partial, the pages that use those aren't rendered. Alloy doesn't record what a layout includes.

A `patch` changeset.

#### Files next to pages in alloy dev (issue #1825)

**A file in `content/` that isn't a page is copied when it's edited or added, and its copy is deleted with it,** like a file in `static/`, with the same rules for conflicts. `_data.yaml`, `_data.yml` and files whose names start with a dot aren't copied, as in a build. With `languages`, a file goes to its language's address: `content/fr/blog/pic.txt` to `/fr/blog/pic.txt`, and `content/en/blog/pic.txt` to `/blog/pic.txt` when `en` is the root language. Before, an edited one kept its old content until a restart, though the terminal said `rebuild complete`.

A whole HTML document without front matter is copied too, as in a build. The content folder can be outside the project: an edited file there doesn't conflict with its own copy.

A `patch` changeset.

#### alloy dev rebuilds with the plugins as last loaded (issue #1474)

`alloy dev` loads the plugins at startup into the state its incremental rebuilds reuse. A full rebuild (a plugin or component change, more than 10 changed files, or the rebuild after a failed one) loads them afresh. **After a full rebuild succeeds, incremental rebuilds use the plugins that full rebuild loaded, not the ones from startup.** That covers every plugin use in `alloy dev`: filters, shortcodes and hooks in rendering, and `onFileChanged` and the Node bridge restart in the watcher. The plugins that are replaced are closed, Node processes included, so editing a plugin again and again doesn't pile them up. **`alloy dev` loads two kinds of plugin copies.** A full rebuild loads its own copies, renders with them and closes them; they never get `onDevServerStart`. The copies `alloy dev` keeps for incremental rebuilds, at startup and after each reload, **each get `onDevServerStart` once**, so a reloaded plugin starts from the same state as at startup: state a plugin sets in that hook is there again after a plugin edit. Anything else the hook does, such as logging, happens again after each reload. It runs before the reloaded plugins are wired into rendering, as at startup, so a filter, shortcode or hook a plugin registers inside `onDevServerStart` works after a reload too. If `onDevServerStart` fails on a reload, `alloy dev` logs a warning and goes on, as it does at startup: the reloaded plugins go live without what the hook would have registered. **When `alloy dev` exits during a rebuild that reloads the plugins, it closes every set of plugins**, the one the reload made included, so no Node process or bridge script is left behind. **Ctrl-C stops `alloy dev` promptly even when a plugin's load never finishes**, in a full rebuild or in the reload after one: shutdown stops that load, and `alloy dev` exits within a few seconds, leaving no Node process or bridge script. One Ctrl-C is enough. **Plugins register when they load, not after slow work in `onDevServerStart` (issue #1491).** Alloy reads what a plugin registered once `onDevServerStart` returns or times out; a hook still running after the timeout that registers something then races that read, and can crash `alloy dev`. Alloy doesn't guard against it: the docs (`docs/content/hooks/index.md` → "Register when the plugin loads") tell plugin authors to register at load and use `onDevServerStart` only to prepare data. A hook that never finishes is the plugin's bug: the plugin timeout stops alloy waiting for it, but the hook keeps running and holds its plugin, so a later rebuild, reload or startup that needs that plugin can stall until `alloy dev` is restarted. Ctrl-C still ends it. It also holds while a hook that ran past the plugin timeout is still running after its rebuild finished. That holds for every kind of plugin: a Node plugin, and a plugin that runs inside alloy (a JS plugin without Node, or a `.wasm` plugin) whose code loops forever. A plugin call that the stop ends, a hook or filter still running or a load, in a JS plugin without Node or a `.wasm` plugin alike, fails with `plugin stopped: alloy is exiting`, and `alloy dev` exits cleanly, never with a panic. A load the stop ends never counts as loaded. Only the stop is turned into that error: any other panic still goes through. **A failed reload is a failed rebuild**: if the plugins load but can't be set up for incremental rebuilds (for example, `onDevServerStart` breaks a data file), the overlay shows why, and the next change runs a full rebuild that reloads them again. `alloy dev` never renders with the plugins the full rebuild replaced. One thing still runs on them: on the next change, their `onFileChanged` hook runs once, before the full rebuild that loads the plugins again.

Before #1474, a plugin edit showed the new plugin, and the next content edit brought back the startup one. A plugin that was broken at startup and fixed later vanished again on the next content edit, so its filters, shortcodes and hooks were gone, and a template that used one failed.

#### Output cleaning order (issue #1255)

`build.clean` (default true) empties the output directory before a build. The clean itself is correct and stays; **where it sits in the sequence** is what changes.

The order is **validate → clean → create → render → write**. Cleaning previously ran first, so a build that failed validation had already destroyed the previous output before deciding the new one was invalid — a path conflict, detected before rendering needed to touch anything, took down whatever was there in order to report itself.

Nothing depends on the early position. The comment justifying it cites a background static copy (issues #492, #503); issue #507 made that copy synchronous and moved it after rendering. Only the output directory's `MkdirAll` sat between the clean and validation, and `outputDir` is not otherwise used in between.

**Cleaning is not mode-dependent.** `alloy build`, `alloy serve`, and `alloy dev` all clean on a full build, including dev's mid-session full rebuild. A plugin or component edit is effectively a restart: plugins can affect any page, and Alloy cannot know which pages a given plugin touches, so every page is re-rendered. The clean is what makes that safe — without it, output belonging to pages the *previous* plugin version generated survives alongside output from the new one, and the site becomes a mix of both. Skipping the clean to keep a dev server up would trade a visible failure for silent stale output, which is the worse bargain.

Cleaning mid-session costs nothing on the success path: a successful plugin edit re-renders every page with no window in which the site is unavailable.

**What is guaranteed on failure, and what is not:**

| Failure | Previous output |
| --- | --- |
| Anything before rendering begins — path conflict, alias, permalink, or an `onAfterValidation` plugin error | Preserved. The build returns before the clean runs. |
| Rendering and later — template, filter, or plugin error while rendering | Emptied. The clean has already run. |

The boundary is the **phase**, not a list of error types: everything in the pre-render validation phase preserves output, everything from rendering onward does not. `onAfterValidation` is the last hook that can fail before rendering, so the clean belongs after it — cleaning immediately after conflict detection would leave a window where a plugin-authoring error destroys output without a single page having been rendered.

The second row is a documented limit, not an aspiration. Preserving output across *any* failure means building into a temporary directory and swapping on success — a different design, not promised here.

`build.clean: false` is unchanged: it suppresses the clean entirely, in every mode. An incremental rebuild still deletes the old files of a page that moved or is gone (issue #1824).

The case this ordering protects is narrow but total. A conflicting file added during `alloy dev` is handled by the incremental path, which never cleans, so the site keeps serving and the error appears in the console. But a plugin edit while that conflict is unresolved escalates to the full build — and before this change, that emptied the output directory and left the running server answering 404 for every page, over a collision between two content files the plugin edit had nothing to do with.

In dev mode, after the initial full build, the file watcher triggers incremental rebuilds on changes. Alloy renders the changed pages and those that depend on a changed file, as below. It doesn't track which page reads which data (see "A data file edit doesn't re-render every page"). The pipeline function `BuildIncremental(cfg, contentMap, previousCache, changedFiles)` accepts a previous build cache and only rebuilds affected pages. **Disk output (issue #581)**: `BuildIncremental` must write rendered pages to the output directory using the same page-writing logic as `Build()`. Only changed pages are written — asset/passthrough copying is handled by existing watches. Integration test coverage in `internal/pipeline/build_test.go`.

**Content-hash change detection** (SHA-256, stored in `.alloy/cache.json`):
- On incremental rebuild, skip unchanged files entirely (no re-parse, no re-render)
- Config changes trigger full rebuild
- `BuildResult.PagesSkipped` reports how many pages were skipped via cache

**Shared data changes** — A change in a `_data.yaml` re-renders every page in its folder and subfolders (issue #1306), and no other page but their translations (issue #1831, see "Known gaps" below). An edit in `data/` re-renders only some pages (see "A data file edit doesn't re-render every page"). Per-page content-hash detection still prevents unnecessary work for pages whose own content hasn't changed.

**List and tag pages stay current (issue #1320).** On a site that has a collection or a taxonomy, an incremental rebuild re-renders every page and regenerates the taxonomy pages, as a full build does, when either of these happens:

- a page's front matter changes
- a page is added or removed, in any content format (`.md` or `.html` by default). A page that is removed and later added back counts as added.
- a page's body changes, on a site with an `onContentLoaded` or `onDataCascadeReady` hook, whatever the hook's `pages:` scope (issue #1437). A hook can build a field from a page's body, such as an excerpt from its `html`, and lists show what these hooks add. Before #1437, such a field stayed stale on list and tag pages after a body-only edit.


**After a content hook fails, the next rebuild re-renders everything (issue #1457).** In `alloy dev`, when a rebuild drops an `onContentLoaded` or `onDataCascadeReady` hook's changes, the next rebuild re-renders every page and regenerates the taxonomy pages, as above. It stays that way until a rebuild applies every content hook's changes. A hook's changes are dropped when it returns an error, runs past its time limit, returns the wrong number of pages, or returns an entry that matches no page. That holds for an incremental rebuild, where all four are only warnings, and for a full rebuild in `alloy dev`, where a timeout is only a warning (an error or a wrong count already fails the full rebuild, and the next one is full again, #1316). Unlike the cases above, it applies whether or not the site has a collection or a taxonomy: any page's own layout can show what the hook adds. A one-shot `alloy build` is unaffected: it builds every page each time, and a timeout there is a warning, as before. Why: the failed rebuild writes its pages without the hook's fields, and later rebuilds re-render only what changed, so the rest kept that output until something re-rendered everything.

A tag page whose last page leaves is deleted, as a full build would leave it out. Virtual pages from plugins re-render too, since a plugin can build one from other pages' front matter. A draft or expired page that the build leaves out is still a page Alloy has seen, so it doesn't count as added on every rebuild.

A collection counts whether it's declared in `collections:` config or comes from a section whose permalink has date tokens (`:year`, `:month`, `:day`). A site with no collection and no taxonomy stays incremental: only the changed page, and any page that declared it as a dependency, is re-rendered. **Known gap:** on such a site a page can still list others through `site.pages` (a nav menu, for example), and it keeps the old values until that page is re-rendered or the next full build, such as a restart. Fixing this needs Alloy to know which pages read which data, which is the data graph explored in #1326. Without either hook, a body-only edit stays incremental: a list shows only front matter then, which the edit doesn't change. Other hooks, such as `onPagesReady`, don't count.

Why: a page that lists other pages (a `collections.*` loop, a taxonomy page) reads their front matter. Alloy doesn't record which pages read which data, so it can't re-render just the readers. Before #1320, a list page kept its old list and a new tag got no page until a restart.

Known gaps:
- A summary taken from the body (no `summary:` in front matter) can still go stale on a list page after a body-only edit.
- After an edit to a `_data.yaml`, pages outside its folder that list its pages, and the taxonomy pages, keep the old values until a restart (issue #1831, not planned). That's the maintainer's decision: rendering the whole site after each such edit is too slow with server-side rendering. The docs say to restart.
- When a page expires or goes live while `alloy dev` runs, the next rebuild removes or writes it, but lists and taxonomy pages follow only after a front matter change, a page added or removed, or a restart. The docs say so.
- With `languages`: when an `onContentLoaded` hook sets a page's title from its text, a translation keeps the old title until it's rendered.
- Deleting the whole content folder, or a site's last page, leaves old output until a restart. So does a page at `/report.html/` that becomes a copied file.
- When removing the only language's folder makes `content/` itself the source, the files there are copied after a restart.

A precise fix records which data each page reads. That's tracked in #1326 (see "Data Read Tracking (TrackedDrop)" under Future Features).

**Hooks see every page in an incremental rebuild (issue #1377).** `onContentLoaded` and `onDataCascadeReady` run on every page in an incremental rebuild, as in a full build, not only on the pages it re-renders. So what they add to a page's front matter is on every page that a re-rendered page lists through `site.pages`, as in a full build.

- **Same input as a full build.** Each hook gets every page, in the same order and with the same fields as in a full build. For `onContentLoaded` that includes each page's rendered body (`html`), so every page's body is rendered too. `onDataCascadeReady` gets each page's `path`, `url` (issue #1391) and `data`, as in a full build, with no `html`. A hook is asked again on every rebuild, not answered from a previous one, so a hook whose result changes between builds, such as one that reads the time or another page, gives its new result.
- **Only the pages that need it are re-rendered.** Running the hooks on every page doesn't change which pages go through their layout and get written: only the pages an incremental rebuild already re-renders.
- **`onContentTransformed` is unchanged.** It changes only a page's own HTML and table of contents, which only that page's output shows, so it still runs only on the pages that are re-rendered.

Why: an incremental rebuild reads every page from disk, so a page it didn't hand to the hooks came back without what they add. A page listing it showed the field on the edited page only. In a measured case with three pages and a layout that lists them, a full build gave `L/D` (one field from each hook) for all three, and a rebuild after editing one page gave it for that page only.

Cost: rendering every page's body takes about 14ms for 1,000 pages. A hook takes what it takes in a full build, about 0.1–0.2s for a simple hook over 1,000 pages on QuickJS or Node. An incremental rebuild of one page on that site took about 15ms before.

This matters most on a body-only edit, and on a site with no collection and no taxonomy: on a site that has one, a front matter change already re-renders every page (issue #1320), so every page already went through the hooks.

Not part of this rule: `collections.*` items don't carry what these hooks add, in a full build either, since collections are built before the hooks run (issue #1385).

Tests: `internal/pipeline/incremental_hooks_all_pages_test.go`.

**A broken data file in alloy dev (issue #1608).** When a data file breaks while `alloy dev` runs, the rebuild keeps the last good data and renders the pages with it (issues #719 and #1018), and the browser's error overlay names the file. The rebuild reports the error without failing, as it does an output path conflict (issue #1238). The error stays, whatever else is edited, until the data loads again: the file is fixed or deleted. The same goes for the other errors the data reload can give, such as two files with the same key. Before #1608, only the terminal said so, as `warning: reloading site data: …`, and the overlay was empty. An ordinary page still isn't re-rendered by a data edit alone (issue #1288, not planned). A `patch` changeset.

**Data file changes and PipelineState (issue #717)** — In dev mode, `PipelineState` is created at server startup, and again each time a successful full rebuild reloads the plugins (issue #1474). Each one is reused across the `BuildIncremental` calls that follow it. `PipelineState.SiteData` is loaded from `cfg.Structure.Data` at creation time. When data files change on disk during a dev session, `BuildIncremental` must re-load site data from disk and update `PipelineState.SiteData` before `processPagination` runs. Without this, paginated virtual pages that reference `site.data.*` use stale data — new items are invisible, modified values don't appear, and removed items persist as ghost pages. Data file changes must also invalidate all paginated pages whose `pagination.data` references the changed data source, forcing re-rendering even when the source template's content hash is unchanged. **Error resilience (issue #1018)**: when `loadSiteData` returns an error during the data reload (e.g., a missing external data file or an external-vs-directory key collision), `BuildIncremental` logs the error as a warning and preserves the previous `ps.SiteData` — pages continue rendering with stale data rather than crashing or producing empty output.

**Data from onAfterValidation in alloy dev (issue #1681).** When a data file changes, the rebuild loads the data again and runs both hooks that can change it, in the order of a full build: `onDataFetched`, then `onAfterValidation`. The second gets the new data as `cascade`, and the site's output paths as the rebuild knows them as `outputPaths`. If it fails, the rebuild warns and goes on with the data it has, as for `onDataFetched`. Before #1681, only `onDataFetched` ran, so what `onAfterValidation` had added to `site.data` was gone until the next full rebuild. A `patch` changeset.

**A data file edit doesn't re-render every page (decided in #1288 and #1326).** After an edit in `data/`, `alloy dev` re-renders only the pages paginated over `site.data`, and those for which a plugin named the file in `addDependencies`. Any other page that prints the data keeps the old value until it renders again, or until `alloy dev` is restarted. This is deliberate:

- **Rendering every page is too slow to force on a site.** With SSR or heavy plugins, it can take more than 16 seconds for each edit. A timing on a plain blog doesn't show that.
- **Tracking which page reads which data is too complex** for what it saves (#1326).
- **A restart is the way to see it on every page.** The docs say so.

Don't open this again as a bug.

**Sources stay after a data file edit (issue #1402).** When a data file changes in `alloy dev`, the rebuild reloads the data files from disk, as above, and keeps every source (plugin, REST and GraphQL) as it was last fetched. `site.data` after the reload holds both:

- **Data files:** read again from disk.
- **Sources:** the values from the last fetch, which is the startup build or the last full rebuild. The rebuild doesn't fetch them again, so it makes no network calls and doesn't call any plugin source. A source's data changes only on a restart or a full rebuild.
- A source whose `as` is a data file's key replaces that file's data, as in a full build, and counts as a source after a data hook (issue #1396).
- `onDataFetched` runs again on the reloaded data, as in a full build. It gets each source's value as fetched, not the value the hook returned last time, so a hook that changes a source doesn't apply its change twice.
- `alloy.data` in JS plugins, with or without Node, gets the same data as templates (issue #1509 for Node). WASM plugins have no `alloy.data`.
- If the data directory is deleted, the sources still stay.
- The same holds when `alloy dev` starts on a site with no content pages yet, which takes an early return in `Build` (issue #1411).

Before #1402, the reload replaced all of `site.data` with the data files, so every source was missing from `site.data` until a restart.

Tests: `test/integration/dev_keep_sources_test.go`. They drive the real `alloy dev` binary, since `cmd/dev.go` hands the startup build's data to the rebuilds.

**Template invalidation** — Template changes invalidate pages that use that specific template (tracked via the layout resolution step), not all pages in a stage.

**Virtual page incremental rebuild (issue #970)** — Virtual pages injected by `onPagesReady` must participate in incremental rebuilds. The ordering problem: `pagesToRender` and `renderRelPaths` are decided before `applyBatchContext` runs `onPagesReady`, so virtual pages are always filtered out. Fix: the build cache tracks which `RelPath` values were virtual pages in the previous build via `TrackVirtualPage(relPath)` and `VirtualPagePaths()`. On incremental rebuild, `BuildIncremental` merges the previous build's virtual page RelPaths into `renderRelPaths` after the content-hash comparison but before the post-pagination `pagesToRender` rebuild. When `onPagesReady` recreates the virtual pages, their RelPaths match the pre-populated set and they are included in `pagesToRender`. After the build, the cache is updated with the current build's virtual page RelPaths — if a plugin stops returning a virtual page, its RelPath is not tracked in the new cache and it will not be rendered in future builds. This is the naive approach: all virtual pages from the previous build are re-rendered on every incremental rebuild. Selective rebuild via file dependency tracking is a separate optimization (issue #1058). **Build()→BuildIncremental() handoff (issue #1061)**: `Build()` must also track virtual page RelPaths in its result cache. In `cmd/dev.go`, `Build()` runs first and its `result.Cache` is passed to `BuildIncremental()` for subsequent rebuilds. Without tracking in `Build()`, the first `BuildIncremental()` after a full build has no virtual page RelPaths to pre-populate. **Empty-key guard (issue #1061)**: `SetHash` must silently discard calls with an empty key. Taxonomy pages have empty `RelPath`, and the `SetHash` loop in `Build()` passes `SetHash("", hash)` for each one — a spurious cache entry that is harmless today but a latent bug if anything queries the cache by empty key. **Non-nil empty slice (issue #1061)**: `VirtualPagePaths()` must return a non-nil empty slice (not nil) when no virtual pages are tracked, to prevent nil-pointer issues in callers that range over or append to the result.

**File-derived virtual page selective rebuild (issue #1058)** — Optimizes the #970 naive approach where all virtual pages from `onPagesReady` are re-rendered on every incremental rebuild. When `previousCache` is not nil (true incremental rebuild), `BuildIncremental` uses the `dependencies` field on virtual pages to determine which need re-rendering:

1. After `applyBatchContext` injects virtual pages via `onPagesReady`, iterate pages not in `discoveredPaths` (i.e., virtual pages from `onPagesReady`)
2. For each virtual page:
   - If the page is **new** (its RelPath is not in `previousCache.VirtualPagePaths()`) → add to `renderRelPaths` regardless of dependencies — a page must render at least once before dependency filtering applies
   - If `Dependencies` is nil → add to `renderRelPaths` (safe fallback)
   - If `Dependencies` is non-nil → add to `renderRelPaths` only if any dependency path appears in `changedFiles`
3. When `previousCache` is nil (initial build), all virtual pages are added to `renderRelPaths` regardless of dependencies

**Path normalization**: Both `changedFiles` entries and `page.Dependencies` values must be normalized to forward-slash project-relative paths before comparison. Use `filepath.ToSlash()` on `changedFiles` (which may contain OS-native separators from the file watcher) and store dependency paths as forward-slash strings (as received from plugin JS). The cache's `virtualDependencies` keys must also use forward-slash paths.

The `dependencies` field on virtual page objects is read by `virtualPageFromMap` and stored as `Dependencies []string` on `content.Page`. `nil` means "not declared" (always re-render); `[]string{}` means "declared as empty" (never invalidated by file changes); `[]string{"foo.html"}` means "invalidated when foo.html changes".

**Malformed dependency validation**: Malformed `dependencies` values produce a hard error that fails the `onPagesReady` hook invocation. This is strict-by-design: dependencies come from plugin code (not user-authored content), so malformed values indicate a plugin bug that should fail loudly rather than silently degrading to "always rebuild". Validation rules: (1) If `dependencies` is present but not an array (e.g., `dependencies: "not-an-array"`) → error: `"dependencies must be an array, got <type>"`. (2) If the array contains a non-string entry (e.g., `dependencies: [42]`) → error: `"dependencies[N] must be a string, got <type>"`. (3) If an entry resolves to an empty or current-directory path after `filepath.Clean` → error: `"dependencies[N]: empty or current-directory path"`. (4) If an entry is an absolute path → error: `"dependencies[N]: absolute paths not allowed"`. (5) If an entry escapes the project root (e.g., `"../../etc/passwd"`) → error: `"dependencies[N]: path escapes project root"`. Valid entries are normalized via `filepath.ToSlash(filepath.Clean(s))` before storage.

**Untracked layout partials (issue #781)** — When a changed file under `layouts/` is not tracked as a direct layout for any page (`InvalidatedPages()` returns nil), treat it as a partial and rebuild all pages. The cache only tracks direct `page → layout` dependencies; `{% include %}` / `{% render %}` partials are resolved by the Liquid engine at render time without Alloy's knowledge. The conservative full-rebuild fallback is correct (no false negatives) and matches the `ComponentChange` pattern. Precise partial dependency tracking is a future refinement.

**Component invalidation** — Handled entirely in Phase 2. A component definition change triggers re-SSR of all pages using that component (tracked via `componentToPages` in `.alloy/components.json`). Phase 1 is untouched. See Section 6.

### Plugin Dependency Tracking — Targeted Incremental Rebuilds (issue #1100)

Plugins that transform page output based on external files (SSR components, Sass partials, translation files, schema files) have no way to tell Alloy about those dependencies. When those files change during `alloy dev`, the watcher doesn't know which pages are affected, so either no rebuild fires or a full rebuild is required.

Plugin dependency tracking solves this with two primitives:

1. **`addDependencies` in per-page hook returns** — The plugin reports which external files influenced this page's rendered output (§5 per-page hooks). The pipeline extracts these and builds a reverse index in the build cache: dependency path → set of page RelPaths.

2. **`invalidateByDependency` in `onFileChanged` return** — When a watched file changes, the plugin identifies which changed files are dependencies. The dev server uses the reverse index to determine which pages to rebuild incrementally.

**Cache infrastructure.** The cache maintains a `pageDependencies` reverse map parallel to the existing `virtualDependencies` (issue #1058) but for content pages:

```
pageDependencies:
  "elements/rh-icon/rh-icon.js" → {"index.html", "about/index.html"}
  "elements/rh-card/rh-card.js" → {"index.html"}
```

`TrackDependency(pageRelPath, depPath)` records a content page's dependency on an external file. `PagesForDependency(depPath)` returns all page RelPaths that depend on the given file. `ClearDependencies()` resets all page dependency tracking without affecting content hashes, template tracking, or virtual page tracking. Dependencies are cleared and re-tracked on each build from the current hook output — stale entries from previous builds do not persist.

**Dev server rebuild flow** (issue #1100):

```
1. User edits elements/rh-icon/rh-icon.js
2. Watcher fires, classifies as PassthroughChange
3. Passthrough recopy runs (client JS updated in _site/)
4. onFileChanged fires → plugin returns:
     { invalidateByDependency: ["elements/rh-icon/rh-icon.js"], restart: true }
5. Dev server calls ParseFileChangedResult to extract the return value
6. Dev server looks up cache: PagesForDependency("elements/rh-icon/rh-icon.js")
     → ["index.html", "about/index.html"]
7. If restart: true, dev server restarts the Node bridge subprocess
8. Dev server adds dependency path to changedFiles and calls BuildIncremental
9. BuildIncremental checks each changedFile against PagesForDependency in
   previousCache — matching pages are added to pagesToRender even if their
   content hash is unchanged
10. onPageRendered fires in the fresh Node process — plugin re-renders,
    returns addDependencies again (deps may have changed)
11. Cache updated with current dependencies, browser reload broadcast
```

**A JS plugin's result counts, with or without Node (issue #1500).** A JS plugin's hook result arrives as an ordered map, since plugins keep key order (issue #1374). `invalidateByDependency` and `restart` from it are read exactly as from a plain map, with the same warnings for values of the wrong type. Before #1500 the parser took only a plain map, so both were ignored for every JS plugin. Tests: `internal/plugin/file_changed_runtime_test.go`, `test/integration/file_changed_results_test.go`.

**`restart: true` — Node bridge restart.** When dependency files are JS modules that were `import()`-ed by the plugin, Node's ESM module cache holds stale references. `restart: true` tells Alloy to restart the Node bridge subprocess before running the incremental rebuild, so the plugin re-imports fresh module code. This is only needed when the plugin executes dependency files as code (e.g., SSR importing component definitions). Plugins that read dependency files from disk via `fs.readFile()` (Sass, i18n, etc.) do not need restart — they get fresh content on the next invocation automatically.

**Limits of `restart: true`, documented (issues #1492, #1503, #1504, #1505).** `restart` became reachable from JS plugins with #1500; these are documented under `onFileChanged` in the hooks docs rather than changed:
- It takes effect only on a change that rebuilds: the watcher returns before the restart when a change is only recopied (#1504). Returning `invalidateByDependency` too makes the change rebuild.
- `NodeRuntime.Restart` evaluates the plugin files again but doesn't run `onDevServerStart`, so what the plugin registered there is lost until the next full rebuild (#1503).
- A restart that fails shows the error and skips that change's rebuild (#1492). If the change itself needed a full rebuild, that need is dropped; one already owed from an earlier failed build stays owed. The runtime is then left with no bridge, and every call into it passes through unchanged with no error: filters return their input, shortcodes their inner content, hooks their payload, and its `onFileChanged` no longer asks for anything, until a later restart succeeds or the next full rebuild loads the plugins again (#1505). `RestartNodeRuntimes` restarts every Node runtime, so another plugin's `restart: true` retries the failed one too. That replaces #1499's "a restart that fails on every change", which overstated it: after the first failure, the plugin's own `onFileChanged` no longer runs, so only another plugin's restart request retries it.

**Dependency tracking is independent of virtual page dependency tracking (issue #1058).** Virtual page dependencies are declared in `onPagesReady` via the `dependencies` field on virtual page objects and tracked via `TrackVirtualDependency`/`InvalidatedVirtualPages`. Content page dependencies are declared in per-page hooks via `addDependencies` and tracked via `TrackDependency`/`PagesForDependency`. Both use reverse maps in the cache but are stored separately and cleared independently.

### Memory Efficiency — BuildResult.RenderedContent (issue #1098)

`BuildResult.RenderedContent` is a `map[string]string` that holds every page's final rendered HTML, keyed by `RelPath` (or `URL` for generated pages). This duplicates the `page.RenderedBody` `[]byte` already held in memory, roughly doubling peak memory for page bodies. Calling `page.HTML()` to populate the map also caches a `renderedStr` string field on each page — a third reference to the same data. For a site with 3000 pages averaging 500KB of output, this is ~1.5GB of unnecessary heap per copy. In dev mode this peak recurs on every rebuild.

**No production consumers.** `grep RenderedContent` across all non-test Go code finds only the struct field declaration and the two population sites (in `Build()` and `BuildIncremental()`). The dev server serves from `_site/` on disk via `http.ServeFile`. `cmd/build.go` and `cmd/dev.go` read only `.Cache` and `.SiteData` from the result. Every reader is a test file.

**Opt-in via `BuildOptions.CaptureRenderedContent`** (default false). When false, `Build()` and `BuildIncremental()` skip the `renderedContent` map population loop entirely and set `BuildResult.RenderedContent` to nil. When true, the map is populated as before. `BuildWithContent()` — the test utility — must always force `CaptureRenderedContent: true` regardless of what the caller passes, preserving backward compatibility for all existing tests.

**`onBuildComplete` hook payload** must not include rendered HTML content. The documented payload shape is `{ pageCount, duration, errors, outputDir }` (see §5 read-only hooks table). The pipeline must pass a trimmed payload matching this shape, not the full `*BuildResult`. This eliminates the JSON serialization of all rendered HTML to Node plugin subprocesses on every build — a transient third copy of the entire site's output. `outputDir` is the configured output directory path (`cfg.Build.Output`) passed through as-is — a cheap string field that plugins need to write post-build artifacts (e.g., `search-index.json`). Plugin subprocesses run with CWD set to the project root, so relative paths like `_site` resolve correctly via `path.join(result.outputDir, ...)`. It was accidentally omitted in the initial trimming (issue #1110).

**Release `page.RenderedBody` after disk write (issue #1107).** With #1104 (Directions 1+2), `BuildResult.RenderedContent` (the second copy) is eliminated for production builds and the `onBuildComplete` payload no longer serializes rendered HTML. The remaining bottleneck is `page.RenderedBody` — the `[]byte` holding each page's rendered HTML from the render stage through output writing. Currently all pages' `RenderedBody` slices live simultaneously in heap, so peak memory is O(total site HTML). Releasing each page's `RenderedBody` immediately after its output write converts peak to O(largest single page).

`Page.ReleaseRenderedBody()` nils `RenderedBody`, clears the cached `renderedStr` string (so `HTML()` returns `""`), and nils `FormatBodies`. The method is idempotent and safe to call on pages with no rendered data.

**`Page.SetRenderedHTML(s string)` (issues #1185, #1189)**: When applying hook results back to page state, the pipeline has a Go string (from QuickJS `GetPropertyStr().String()` or JSON unmarshal). `SetRenderedBody([]byte(html))` converts string→`[]byte` (allocation), clears the cached `renderedStr`, and then the next `HTML()` call converts `[]byte`→string again (second allocation). `SetRenderedHTML(s)` stores both representations simultaneously: `RenderedBody = []byte(s)` and `renderedStr = s`. The `[]byte` conversion still happens (needed for file writers that read `RenderedBody`), but the cached string survives so `HTML()` returns it without re-conversion. `SetRenderedBody` must still clear the cached string (existing behavior) so code paths that set raw `[]byte` don't serve stale `renderedStr`. The pipeline uses `SetRenderedHTML` in hook result application sites (`fireContentTransformedHooks`, `dispatchPostRenderHooks`) where the source is already a string.

**Pipeline ordering.** The `CaptureRenderedContent` map (when enabled) must be built BEFORE the output write loop, not after it — release makes the post-write position read nil `RenderedBody`. In `Build()`: after SSR Phase 2 transforms `RenderedBody`, and before the output writing loop, build the `renderedContent` map if `CaptureRenderedContent` is true. Then, after writing each page's primary output, alternate format outputs (`FormatBodies`), and alias redirect files, call `page.ReleaseRenderedBody()`. In `BuildIncremental()`: the `renderedContent` map is already built before SSR and output writing; after writing each page's output and alias files, call `page.ReleaseRenderedBody()`. Subsequent pipeline stages (sitemap generation, cache building) read page metadata (`URL`, `Date`, `Content`) not `RenderedBody`, so they are unaffected by the release.

**Expected impact.** For a 3000-page site averaging 500KB rendered output: current peak ~1.5GB for `RenderedBody` alone → reduced to ~500KB (largest single page). Combined with #1104 eliminating the second copy, total peak drops from ~3GB to ~500KB for page bodies.

---

## 3. Data Cascade

Simplified from 11ty's model. **3 levels, last wins:**

```
1. Global data              (data/*.yaml, data/*.json)
2. Directory data            (content/blog/_data.yaml — cascades into subdirs)
3. Front matter              (per-file YAML/TOML block)
```

Plugin hooks change page data imperatively through hook chaining — each plugin sees cumulative state from prior hooks: `onContentTransformed` and `onContentLoaded` change pages, and `onPagesReady` only adds them (issue #1430). They are not cascade levels.

### Where a failing value came from (issue #1543)

A page's data is merged from global data files, each folder's `_data.yaml`, its front matter, pagination's `as:` variable and plugin hooks. After the merge nothing records which layer a value came from, so when a template fails on a value, the author has to search the cascade for the file to fix. Now a failed build names it.

- **Which values:** Alloy reads the failing line (`markup` from #1542) and names the source of each `page.…` and `site.…` path on it, and of the pagination variable (`member.…` for `as: member`). A line with two or three such values names two or three sources. No change to Liquid is needed.
- **Which source:** only the layer whose value the page used. A value in front matter that's also in `_data.yaml` names the front matter.
- **What it names:**
  - a data file, `_data.yaml` or front matter: the file, from the project root, and the line, where it's known. YAML files carry lines (`yaml.Node`). TOML and JSON data files name only the file.
  - a value a plugin hook set or changed: the plugin's file and the hook, such as `plugins/zero.js` and `onContentLoaded`.
  - a pagination variable: the data it came from, such as `data/team.yaml`, line 2.
- **Names** use dots and list indexes: `page.count`, `site.data.settings.count`, `site.data.team[1].count`, `member.count`.
- **Where it shows:** in `.alloy/build-errors.json` as `values`, a list of `{name, file, line}` or `{name, plugin, hook}`; in the terminal and the `alloy dev` overlay as one line per value:

  ```
  Error: …: Liquid error: divided by 0
    file:   layouts/default.liquid:3
    page:   content/blog/post.md
    markup: {{ 10 | divided_by: page.count }}
    page.count came from content/blog/_data.yaml, line 2
  ```

  A value a hook set reads `page.count was set by plugins/zero.js in onContentLoaded`.
- **A value that isn't set (issue #1686)** is listed too, in its place on the line: `page.perMinute isn't set`, and `{"name": "page.perMinute", "unset": true}` in `values`. It's often the cause, such as a typo in a field's name. It counts for `page.…`, `site.data.…` and the pagination variable. A field that a file has without a value (`count:`) is set: the error names that file. Before #1686, only the other values on the line were listed.
- **Cost:** Alloy works it out only after a failure, by running the failing page's cascade again with tracking on, so a build that passes pays nothing in time or memory.
- **When it can't trace it,** for example because a hook gives a different result the second time, it leaves `values` empty and the terminal says `Alloy couldn't trace where the values on this line came from.`
- **Never the wrong source (issue #1720):** when a template or partial gives `page` another meaning, the value isn't the page's, so Alloy says that it couldn't trace it. That goes for `increment` and `decrement`, a loop, `render … with … as page`, a partial that two callers give different values, and `{% include 'cards/page' %}`, where Liquid sets a variable named after the partial.
- **A slug that is a number (issue #1736):** `page.slug` is always text, so the number `123` from a hook counts as the same value as the text that the template gets.

Depends on #1542. Docs: the error output in the CLI docs, and a line in `docs/content/content/data-cascade.md`. A `minor` changeset.

### Directory Data Cascading

`_data.yaml` cascades down into **all descendant directories**, not just those with their own `_data.yaml`. A child directory's `_data.yaml` can override parent values:

```
content/_data.yaml          → applies to all content
content/blog/_data.yaml     → merges over parent, applies to blog/ and all subdirs
content/blog/2024/_data.yaml → merges over parent, applies to blog/2024/ and its subdirs
```

A page at `content/blog/2024/march/post.md` inherits from the nearest ancestor `_data.yaml` — the lookup walks up through `blog/2024/march/`, `blog/2024/`, `blog/`, `content/` until a `_data.yaml` is found. Most directories will not have their own `_data.yaml`; they rely entirely on ancestor inheritance.

### Merge Rules
- Objects are **deep-merged** (nested keys merge recursively)
- Arrays are **replaced** (not concatenated) — predictable, but be aware of the implications:
  ```yaml
  # content/blog/_data.yaml
  scripts: ["analytics.js"]

  # content/blog/my-post.md front matter
  scripts: ["custom.js"]

  # Result: scripts = ["custom.js"] — NOT ["analytics.js", "custom.js"]
  # Front matter replaces the entire array, it does not merge with the parent.
  # To include both, list all values in the front matter array.
  ```
- Front matter always wins over directory data, which wins over global data
- **Both rules hold at every level (issue #1680).** An object in front matter or `_data.yaml` merges with an object from a data file, a source or a data hook, at every depth, and the higher level's keys win. It replaces a list or a single value at a lower level. The merge makes a new object for the page: `site.data` and the other pages keep theirs. Before #1680, the lower level won in all these cases: with `name: Data` in `data/author.yaml` and `author: {name: Ana}` in front matter, `page.author.name` was `Data`. A build error names the file each value of a merged object came from (issue #1543). A `minor` changeset with a migration note, since a page can show other values than before.
- **The file of an object with nothing in it (issue #1770).** A build error names the file of an empty object too, such as `{}` in `data/author.yaml`: `page.author.size came from data/author.yaml`. That goes for data files, `_data.yaml` and front matter, at every depth. An empty object still doesn't replace the keys of a lower level, and when another file gives the object its keys, the error names only that file. No changeset: these messages aren't released.

### Performance: Layered Lookup, Not Deep Copy

Global and directory data are loaded once and **shared by pointer** across all pages. Only front matter is per-page. This avoids copying shared data for every page:

```go
type PageContext struct {
    Global      *map[string]any   // shared across ALL pages
    Directory   *map[string]any   // shared across directory
    FrontMatter map[string]any    // per-page only
}
```

Deep merging happens **lazily** — only when a nested key is accessed at multiple cascade levels (e.g., global has `author.name`, front matter has `author.email`). Pages that never access conflicting nested keys pay zero merge cost.

**Plugin mutation model**: Go-native hooks that receive cascade data get the shared pointer, not a copy — mutations apply globally and all pages see the changes. However, plugin hooks (QuickJS, Node) cross the JSON serialization boundary: the payload is serialized to JSON on dispatch and the return value must be deserialized and applied back. For these hooks, JS-side mutations to the payload are lost unless the return value is captured and written back to page state (same pattern as `onContentLoaded`). Plugin trust is the user's responsibility (same model as npm packages, 11ty plugins, Hugo modules). If a plugin corrupts the cascade, that's a bad plugin, not a framework bug.

**QuickJS native object fast path (issue #1180)**: Per-page hook payloads (`onPageRendered`, `onFormatRendered`, `onContentTransformed`) contain large HTML/content string fields (~800KB avg on large sites). The QuickJS `CallHook` type switch must have dedicated `case` branches for `HookRenderedPayload`, `HookFormatRenderedPayload`, and `HookTransformPayload` that build JS objects directly via the QuickJS API — transferring large string fields as native strings (zero JSON serialization), and only JSON-serializing small metadata fields (`frontMatter`, `toc`). On the return path, extract `html`/`content` as native string properties from the JS result object instead of `JSON.stringify`-ing the entire result. This eliminates 4 JSON serialization passes per page for large string fields. The behavioral contract is unchanged — hooks receive the same JS object shape and return the same result shape. See IMPLEMENTATION.md §Plugin System for detailed guidance.

**Pre-compiled JS helpers (issue #1186)**: `invokeHookFastPath` calls `ctx.Eval("__hooks[__callHookName](__callInput)")` per page per hook, re-parsing and re-compiling the same static JS expression on every invocation. `setPayloadFrontMatter` and the inline TOC setup in `callHookTransformPayload` eagerly JSON-parse metadata that the plugin may never access. The fix pre-compiles three named JS functions during `Init()` and invokes them via `ctx.Invoke()` (direct function call, no parse/compile):
- `__callHookByName(name, input)` — replaces the `Eval` in `invokeHookFastPath`. Receives hook name and input as parameters instead of reading globals.
- `__installLazyFM(target, jsonStr)` — installs a lazy getter on the `frontMatter` property via `Object.defineProperty`. Defers `JSON.parse(jsonStr)` until the plugin first accesses `page.frontMatter`. The getter is memoized (returns the same parsed object on repeated access) using a unique sentinel object (not `null`) to distinguish "not yet parsed" from "explicitly set to null" via the setter. The setter allows `page.frontMatter = {...}` or `page.frontMatter = null` to override the lazy value. The property must be `enumerable: true` and `configurable: true` so `Object.keys(page)` and `JSON.stringify(page)` include it.
- `__installLazyTOC(target, jsonStr)` — same pattern for the `toc` property on `HookTransformPayload` objects. Defers `JSON.parse` of the TOC array until accessed. Uses the same unique sentinel pattern. Must be `enumerable: true` and `configurable: true`.

Nil `frontMatter` continues to be set as an empty JS object directly (no lazy getter needed — there is nothing to defer). Nil or empty `toc` is omitted from the object (matching existing `omitempty` behavior). The lazy getter pattern is transparent to plugins — they access `page.frontMatter.title` and `page.toc[0].text` identically. See IMPLEMENTATION.md §Plugin System for detailed guidance.

**Hook chain fast path for `map[string]interface{}` payloads (issues #1188, #1202)**: When hooks chain (hook 1's result feeds hook 2), the payload for hook 2 is `map[string]interface{}` — not a typed struct like `HookRenderedPayload`. The `callHookLocked` type switch must include a `case map[string]interface{}:` branch that uses the **hook name** to determine the payload type: `"onPageRendered"` → `payloadRendered`, `"onFormatRendered"` → `payloadFormatRendered`, `"onContentTransformed"` → `payloadTransform`. Maps for unknown hook names fall through to the default JSON serialization path. The hook name is always available as the `name` parameter and unambiguously identifies the correct extractor — unlike the previous key-content heuristic (`html`/`toc`/`content` presence), which fails when a plugin returns extra keys (e.g., `onPageRendered` returning `{html, toc}` triggers misclassification as `payloadTransform`; issue #1202). The Node IPC path (`splitBodyField` in `EncodeMessage`) retains key-based detection (unchanged by this refactor): `map[string]interface{}` payloads with `html` or `content` use split-body framing; maps without those keys use standard single-header JSON framing. Test coverage: 11 spec tests (4 QuickJS chain maps (including onDataFetched guard), 1 Node IPC standard framing for non-page maps, 2 pipeline end-to-end with chained hooks, plus 4 hook name dispatch disambiguation tests — issues #1202, #1211, #1212).

**Lazy frontMatter and TOC serialization (issue #1187)**: The fast path (issue #1180) still eagerly JSON-serializes `frontMatter` and `toc` on every hook call, even though most post-render hooks never read these properties. On large sites (820 pages), frontMatter serialization alone costs ~3.2 seconds of JSON work on small maps that are never accessed. The fix replaces eager serialization with lazy `Object.defineProperty` accessors backed by Go callbacks: `frontMatter` is installed as a getter/setter pair on all three per-page payload types (`HookRenderedPayload`, `HookFormatRenderedPayload`, `HookTransformPayload`); `toc` is installed on `HookTransformPayload` only when `len(TOC) > 0`. The getter calls a Go callback (`__resolveFM` / `__resolveTOC`) that marshals the pending Go data to JSON on demand, then self-replaces with a data property (caching the parsed value for subsequent reads). The setter replaces the accessor with a writable data property so `page.frontMatter = {...}` works without TypeError. Nil frontMatter resolves to an empty JS object (not null, not undefined), matching pipeline behavior. Nil/empty TOC does not install a lazy getter — the property is absent (undefined), matching omitempty semantics. Behavioral contract is unchanged — hooks see the same JS object shape. See IMPLEMENTATION.md §Plugin System for detailed guidance.

**Memory**: 3000 pages with 50KB shared data ≈ 50KB (shared) + 1.5MB (front matter), not 150MB (deep copies).

### Collections

Not every subdirectory is a collection. Collections are created in three ways:

**Blog collections** — A section with a date-based permalink pattern (containing `:year`, `:month`, or `:day` tokens in `_data.yaml`) automatically collects its children into a section collection. The permalink declaration is what creates the collection; the date in each post's front matter drives URL structure and default sort order. For example, `content/blog/_data.yaml` with `permalink: "/:year/:month/:day/:slug/"` produces `collections.blog` containing all posts in that directory.

**Explicit collections** — A section listed in the `collections:` config becomes a collection regardless of its permalink pattern. This allows non-blog sections (e.g., `releases/`, `changelog/`, `projects/`) to participate in pagination and template loops without requiring date-based URL structure. If a section qualifies both via date tokens and explicit config, it produces a single collection (no duplication). Explicit collections follow all the same rules as date-token collections: section index files are excluded, and standard lifecycle filtering applies (drafts excluded in build mode, included in dev mode; future publishDate and past expiryDate pages always excluded).

**Taxonomy collections** — Cross-cutting groups created by front matter tags, categories, or other declared taxonomy keys. A blog post and a docs page can both be tagged "javascript" and appear in the same taxonomy collection. Tags can be applied to all pages in a directory via `_data.yaml` without repeating the tag in every file's front matter. See the Taxonomies section below.

Regular directories without date-based permalink patterns or explicit `collections:` config entries are just pages — not collections. To group non-blog pages, either add an entry to `collections:` config or use taxonomy tags.

Collections are built once during content discovery, then frozen as read-only data:
- Collections are materialized eagerly — no lazy loading
- Templates access them like any other data

**Hook fields show in collections (issue #1385).** In a layout, every list of pages shows each page with the fields `onContentLoaded` and `onDataCascadeReady` add, as `site.pages` and `taxonomy.pages` on a taxonomy page already do. That covers:

- `collections.<name>`;
- `taxonomies.<name>.<term>`;
- `pagination.items`, on a page that paginates a collection (`pagination.data: collections.<name>`).

Which pages a list holds, and their order, are still decided before those hooks, from each page's own front matter: what its file says, with the `_data.yaml` cascade applied. A page that `onPagesReady` adds joins the lists the same way, by the front matter it is given. `onPagesReady` can't change a page that is already there: it only adds pages (issue #1430). A content hook that changes a page's `tags`, its `date`, or the field its collection sorts by changes what the page shows, but doesn't move the page to another list, change its place in a list, or change how pagination splits the pages. To move a page, change its front matter in its file.

A page with no URL (`permalink: false`) still belongs to its collection, and shows the hooks' fields in every list too, `pagination.items` included (issue #1430).

The rule holds in a full build and in an `alloy dev` rebuild, on QuickJS and Node. Liquid in a page's own content is rendered before the two hooks run, so there no list shows their fields, `site.pages` included.

Before #1385, these three lists held copies of each page made before the hooks, so a field a hook added was empty in them.

Tests: `internal/pipeline/collections_hook_fields_test.go`.

**Pagination's `as:` name shows them too (issue #1426).** On a page that paginates a collection, the name set with `pagination.as` (default `item`) holds the same pages as `pagination.items`, and in a layout it shows them the same way: with the fields `onContentLoaded` and `onDataCascadeReady` add.

- With `perPage` above 1, the name holds the page's group of items, in the same order as `pagination.items`.
- With `perPage: 1`, it holds the one item.
- Front matter filled in from the item, such as `title: "{{ member.title }}"` or a permalink, still uses the item as it was before the hooks. It is worked out when the pages are paginated, and the URL depends on it.
- As with #1385, Liquid in the page's own content renders before the hooks, so the name shows no hook fields there.
- Pagination over `site.data` is unchanged: data items are not pages, and the content hooks don't touch them.
- The rule holds in a full build and in an `alloy dev` rebuild.

Before #1426, the name held a second copy of the items, made before the hooks, so a field a hook added was empty in it even where `pagination.items` showed it.

Tests: `internal/pipeline/pagination_as_hook_fields_test.go`.

**Default sort order**: date descending (newest first). When two pages share the same date, the full datetime is compared (e.g., `2026-04-10T14:30:00Z` sorts before `2026-04-10T09:00:00Z` in descending order). If the datetime is identical or no time component is provided, filename alphabetical ascending is the final tiebreaker. Pages without a date sort after all dated pages, ordered by filename alphabetical ascending. Sort is deterministic across builds.

**Custom ordering** via config:

```yaml
# alloy.config.yaml
collections:
  blog:
    sortBy: "date"          # front matter key to sort by (default: "date")
    order: "desc"           # "asc" or "desc" (default: "desc")
```

**How collections and taxonomies are sorted (issue #1418).** The build sorts every collection, and every taxonomy term's list of pages, when it builds them: after `onPagesReady`, before any page renders. What a template sees is already in order.

- **Collections**: by the collection's `sortBy` and `order`. With no entry under `collections:`, or an entry that leaves them out, `sortBy` is `"date"` and `order` is `"desc"`.
- **Taxonomy terms** (`taxonomies.<name>.<term>`, and `taxonomy.pages` on a term page): always by date, newest first, with the same rules. A collection's `sortBy` and `order` don't apply, since a term holds pages from any section.
- **By date** (`sortBy: "date"`): the page's `date`, compared to the second. `order: "asc"` puts the oldest first.
- **By another front matter key** (e.g. `sortBy: "weight"`): values compare as the `sort` filter compares them (see "How the `sort` filter compares values" below): numbers first, in numeric order, then everything else as text. `order: "desc"` reverses that: text first, Z to A, then numbers, largest first.
- **Missing values go last**, in both orders: a page with no `date` when sorting by date, or without the `sortBy` key. Among themselves they go by path.
- **Ties go by path**, A to Z, in both orders. The path is the page's path under the content directory, such as `notes/n0.md`; for a page `onPagesReady` adds, its `path`.
- **Pages `onPagesReady` adds**: a `date` in the page's `frontMatter` counts as its date, read like a file page's `date`. Such a page has no section, so it only shows up in taxonomies.
- **Order is fixed before the content hooks**: a date or key that `onContentLoaded` or `onDataCascadeReady` changes doesn't move a page (issue #1385).
- **`pagination.items`** over a collection follows the collection's order.
- **`alloy dev`**: a rebuild sorts again, so editing a page's `date` moves it in the lists.
- **Multi-language sites**: each language's lists are sorted on their own.
- **Bad `order`**: any value other than `"asc"` or `"desc"` fails `config.Validate`, with an error that names the collection and the value: `validation error: collections.<name>.order must be "asc" or "desc" (got "<value>")`. An empty `order` means `"desc"`.

Before #1418, the build sorted nothing: collections and term lists came out in file-name order. The docs site relied on that. It lists `releases` with `| reverse` and takes the latest release with `| last`. Once sorted newest first, they take `| first` and drop `| reverse` (`docs/layouts/partials/header.liquid`, `docs/content/releases/index.md`).

Tests: `internal/pipeline/collection_sort_test.go`, and "rejects an unknown collection order" in `internal/config/config_test.go`.

Templates can also sort inline using built-in array filters:

**Liquid:**
```liquid
{% assign alphabetical = collections.blog | sort: "title" %}
{% assign by_author = collections.blog | sort: "author" %}
{% assign recent = collections.blog | sort: "date" | reverse %}

<!-- Sort taxonomy collection by a front matter field -->
{% assign sorted_nav = taxonomies.tags.foundations | sort: "order" %}
{% for page in sorted_nav %}
  <a href="{{ page.url }}">{{ page.title }}</a>
{% endfor %}
```

The `sort` filter is numeric-aware. `{{ collection | sort: "order" }}` sorts `order: 1, 2, 10, 20` as numbers (not `1, 10, 2, 20`).

**How the `sort` filter compares values (issues #348, #1418).** The `sort` filter, with or without a key, and a collection's `sortBy` put values in one order:
1. **Numbers**, smallest first:
   - ints and floats, negatives and fractions included (`-3`, `1.5`, `10`, `10.0`);
   - unquoted front matter integers from 2^63 to 2^64 − 1, which YAML reads as `uint64` (`9223372036854775808`);
   - strings of digits only (`"10"`), however long (issue #1443): `"9223372036854775808"`, past the largest `int`, is a number too, and so is a 400-digit string, past the largest `float64`.

   A string with a sign, a dot or any other character (`"-1"`, `"1.5"`, `"1a"`) isn't a number.
2. **Everything else**, as text: strings, `true` and `false`, and any other value, by its printed form, in byte order (`"B"` before `"a"`).
3. **Missing or nil values**, last.

Every number compares by its exact value, however large (issue #1443): ints, floats and digit-only strings, in any mix. Every finite `float64` is an exact value too, so `9007199254740992.0` equals `9007199254740992`, and `9007199254740993` is larger than both. A `float64` holds whole numbers exactly only up to 2^53 (9007199254740992). So before, `9007199254740993` and `9007199254740992` compared as equal, and later a whole number and a float still compared as `float64`. That wasn't an order: `9007199254740993` equal to `9007199254740992.0`, `9007199254740992.0` equal to `9007199254740992`, but `9007199254740992` less than `9007199254740993`. Sorting those three in that order changed nothing.

"However large" holds for the value the sort is given. YAML reads an unquoted integer past 2^64 − 1 as a `float64` whenever `strconv.ParseFloat` accepts it (up to roughly 1.8 × 10^308, however many digits it is written with), which keeps about 16 significant digits, before any sort sees it. So unquoted, `18446744073709551616` and `18446744073709551617` both arrive as the same `float64`, exactly 2^64, and sort as equal. When float parsing overflows, YAML keeps it as a string of digits, and it sorts by every digit. Quoted (`"18446744073709551617"`), each is a digit-only string and sorts by every digit. The docs and the changeset say to quote such numbers.

Infinities and NaN are numbers too. `-Inf` (YAML's `-.inf`) comes before every other number, and `+Inf` (`.inf`) after every finite one, a 400-digit string included. NaN (`.nan`) has no value to compare: it comes after every other number, before text. Equal values, such as `7`, `"0007"` and `7.0`, keep their input order in `sort`, and go by path in a collection.

In the `sort` filter and in a collection with `order: "asc"`, a number always comes before text. So `2`, `"10"` and `"1a"` sort as `2, 10, 1a`, whatever order the pages or items come in. A collection with `order: "desc"` reverses that: text first, then numbers. Equal values keep their input order in `sort`, and go by path in a collection.

Before #1418, a number and a text value compared as two strings. With `2`, `"10"` and `"1a"`, that made a loop: `2 < 10` as numbers, `"10" < "1a"` and `"1a" < "2"` as strings. The order then depended on the input order.

Tests: `internal/template/sort_mixed_test.go` and `internal/pipeline/collection_sort_mixed_test.go`.

### Taxonomies

Taxonomies are declared in config. The declaration tells Alloy which front matter keys should organize pages into named groups. Alloy auto-generates taxonomy pages (both the index and per-term pages) but does **not** ship any predefined templates — the user must create the layout.

**Simple declaration (defaults):**

```yaml
# alloy.config.yaml
taxonomies:
  tags:
  categories:
  series:
```

Defaults: `tags` generates pages at `/tags/` and `/tags/:slug/`, uses layout `tags`. Equivalent to:

```yaml
taxonomies:
  tags:
    permalink: "/tags/:slug/"
    layout: "tags"
    render: true                   # default — generate taxonomy pages
```

**Collection-only (no pages):**

```yaml
taxonomies:
  tags:
    render: false                  # no /tags/ or /tags/:slug/ pages generated
```

When `render: false`, the taxonomy data is still built and available in templates as `taxonomies.tags.*`, but no output pages are generated and no layout is required. Useful for tags that organize content into navigation sections without needing browsable taxonomy pages.

Duplicate term slugs are not an error when `render: false` — since no pages are generated, there are no output path conflicts.

**Terms with the same slug (issue #1623).** Two terms with the same slug, such as `C++` and `C` (both `c`), claim the same page, so they stop the build. Terms whose slugs only start the same way don't: `java` and `javascript`, `go` and `golang`, or `CSS` and `CSS Grid` each get their own page. Before #1623, those stopped the build too, with `taxonomy "tags" has duplicate term slugs: [java]`. A `patch` changeset.

**Customized declaration:**

```yaml
taxonomies:
  tags:
    render: false                  # organizational metadata, no pages
  categories:
    permalink: "/sections/:slug/"
    layout: "term"                 # generates pages with custom layout
    render: true                   # default, explicit for clarity
```

A post with taxonomy values in front matter:

```yaml
---
title: "Building Web Components"
tags: ["javascript", "web-components", "lit"]
categories: ["tutorials"]
---
```

This populates:
- `taxonomies.tags.javascript` — all pages tagged "javascript"
- `taxonomies.tags.web-components` — all pages tagged "web-components"
- `taxonomies.tags.lit` — all pages tagged "lit"
- `taxonomies.categories.tutorials` — all pages in "tutorials"

The taxonomy index (all terms) is also available:
- `taxonomies.tags` — map of all tags, each with its list of pages
- `taxonomies.categories` — map of all categories

### Taxonomy Page Generation

When `render: true` (the default), Alloy auto-generates both the index page (`/tags/`) and a page per term (`/tags/javascript/`, `/tags/lit/`, etc.). Both use the **same layout** — one template handles both cases via the template context. When `render: false`, this entire section is skipped — no pages, no layout required, no duplicate term slug checks.

**Layout lookup order** (for `tags` with default layout):
1. `layouts/taxonomies/tags.liquid`
2. `layouts/tags.liquid`

**Layout lookup order** (for `tags` with `layout: "term"`):
1. `layouts/taxonomies/term.liquid`
2. `layouts/term.liquid`

If no layout is found, the build errors:
```
[alloy] ERROR No layout found for taxonomy "tags"
        Expected: layouts/taxonomies/tags.liquid or layouts/tags.liquid
        Build aborted.
```

**Order of taxonomy pages (issue #1814).** Taxonomies come in order of their name. Each has its index page first, and then its terms by name, as in `taxonomy.terms`. So two builds of the same site give the same `sitemap.xml`, for each language too. When several taxonomies have no layout, the error names the first by name. Before #1814 the order changed from build to build. A `patch` changeset.

**Template context:**

The template receives a `taxonomy` object that indicates whether it's rendering the index or a specific term:

```liquid
{% if taxonomy.term %}
  <!-- /tags/javascript/ — showing pages for a specific term -->
  <h1>{{ taxonomy.term }}</h1>
  {% for post in taxonomy.pages %}
    <a href="{{ post.url }}">{{ post.title }}</a>
  {% endfor %}
{% else %}
  <!-- /tags/ — showing all terms -->
  {% for term in taxonomy.terms %}
    <a href="{{ term.url }}">{{ term.name }} ({{ term.pages | size }})</a>
  {% endfor %}
{% endif %}
```

**A term's URL (issue #1778).** `term.url` in `taxonomy.terms` is the URL of the term's page, the same as `page.url` there: with the taxonomy's `permalink`, and with the prefix of the language that the index page is in. Before #1778, it was always `/<taxonomy>/<term>/`, so those links were broken. A `patch` changeset.

The content pages themselves are unaffected — they render with their own layouts as usual. Having `tags: ["javascript"]` in front matter doesn't change how that page renders. It only determines which taxonomy collections the page appears in.

**Undeclared taxonomy keys are ignored.** If a post has `mood: ["happy"]` in front matter but `mood` is not in the `taxonomies` config, no collection is created for it. This prevents noisy collections from arbitrary front matter arrays (image lists, related links, etc.).

**Phase 2 output hashing** — After Phase 1 renders intermediate HTML, the output is hashed. If the hash matches the cached hash, Phase 2 SSR is skipped for that page. This prevents unnecessary SSR work when a page's content hasn't actually changed.

### Template Context

Every template receives:

```liquid
{{ site.title }}          -- from alloy.config.yaml
{{ site.data.navigation }} -- from data/navigation.yaml
{{ page.title }}          -- from front matter
{{ page.content }}        -- rendered content (HTML)
{{ page.date }}           -- from front matter or file date
{{ page.url }}            -- computed permalink
{{ page.collection }}     -- the collection this page belongs to
{{ site.pages }}          -- all pages (for cross-referencing)
{{ collections.blog }}    -- blog section collection (date-based permalink)
{{ taxonomies.tags.javascript }} -- taxonomy collection (cross-cutting)
```

Paginated pages additionally receive:

```liquid
{{ pagination.pageNumber }}    -- current page (1-based)
{{ pagination.totalPages }}    -- total page count
{{ pagination.previousPage }}  -- URL of previous page (nil if first)
{{ pagination.nextPage }}      -- URL of next page (nil if last)
{{ pagination.first }}         -- URL of first page
{{ pagination.last }}          -- URL of last page
{{ pagination.items }}         -- items on current page
{{ <as> }}                     -- alias for pagination.items (name from pagination.as config)
```

The `pagination` and `as` variables are only present on pages with a `pagination` front matter block. Non-paginated pages do not receive them. The `as` variable name is user-defined (e.g., `as: articles` → `{{ articles }}`) and provides a convenient top-level alias for `pagination.items`.

**site.pages in a multi-language build (issue #1573).** `site.pages` is the same list in every language: the content pages of every language, and no taxonomy pages, as on a single-language site. Before, a later language's `site.pages` also listed the taxonomy pages of the languages built before it: with `en` as root and `fr`, the `fr` pages listed the English `/tags/` and `/tags/news/`, and no language listed `/fr/tags/`. A `patch` changeset.

### `site.pages` is built only when a template reads it (issue #1360)

Building `site.pages` means making one template map for every page. Alloy does that only when a template reads `site.pages`:

1. A render that doesn't read `site.pages` does no per-page work for it.
2. When templates do read it, the list is built at most once per render pass, not once per page. The passes are page bodies, layouts, extra output formats, and taxonomy pages.
3. The list is built again after any step that can change a page's front matter or computed fields. Today those are the plugin hooks that run between the body pass and the layout pass (`onContentLoaded`, `onDataCascadeReady`, `onContentTransformed`). So a layout sees front matter a hook added, and a page body doesn't, as before.
4. Templates get the same output as before from `site` and `site.pages`:
   - loops, `size`, `first`, `last`, an index, and `assign`
   - filters such as `where`, `sort` and `map`
   - the other `site` keys (`title`, `baseURL`, `data`, `language`, `collections`)
   - `site` passed whole to a filter (`{{ site | json }}`), and a loop over `site`'s keys
   - in a multilingual build, the pages of every language

   Three uses of `site` itself change. `site` is no longer a map, so the parts of Liquid that work only on a map see it differently. These are accepted:

   | Template | Before | Now |
   |---|---|---|
   | `{{ site \| size }}` | the number of `site` keys | `0` |
   | `{% if site contains "title" %}` | true | false, for any key |
   | `{{ site["size"] }}` | nothing (`site` has no `size` key) | the number of `site` keys |

   `{{ site.size }}` still gives the number of `site` keys.

This applies to `alloy build`, `alloy dev` and `alloy serve`. The full build and the incremental rebuild share the code that builds the template context.

Why: before, every render built the list, whether or not the template read it, once per layout in the chain. The work for one page grew with the number of pages, so a build grew with the square of the page count. In a profile of a 1,000-page build, 83% of the build's own time went to these copies. Measured with a throwaway fix on a plain blog with a two-layout chain (rough numbers, about ±30%):

| | Before | With the fix |
|---|---|---|
| Full build, 1,000 pages | 1.7–2.6s | 0.7–0.9s |
| Title edit in `alloy dev`, 1,000 pages | 1.5s | 0.2s |
| Full build, 4,000 pages | 24.5s | about 4s |
| Full build, 1,000 pages and 20 data files | about 4.5s | 0.9s |

Every output file was identical with and without the fix, except `sitemap.xml`, which differs between any two builds.

Not part of this rule:
- `collections.*` and `taxonomies.*` items are already built once per build.
- A page's front matter still holds a copy of every global data key (see "Performance: Layered Lookup, Not Deep Copy").

---

## 4. Template Engine Architecture

### Abstraction Layer

```go
// Engine interface — Liquid is the only implementation
type TemplateEngine interface {
    Parse(name string, content []byte) (Template, error)
    AddFilter(name string, fn FilterFunc) error
    AddTag(name string, fn TagFunc) error
}

type Template interface {
    Render(ctx map[string]interface{}) ([]byte, error)
}
```

Alloy has one template engine: Liquid, through Notifuse/liquidgo v5 (see "Liquid library: liquidgo v5"), run in-process. It receives the `map[string]any` context from the data cascade with no transformation. All built-in filters (slugify, date, default, etc.) are registered at startup. Shortcodes are registered internally via `RegisterShortcode`, which adds them as custom Liquid tags (via `AddTag`). The `TemplateEngine` interface stays so tests and mocks can stand in for the engine.

### Liquid is the only template engine (issue #1285)

Go `html/template` support is removed. This is a wholesale removal: no compatibility path and no migration guide. Pre-1.0, so no major version bump.

- **No engine setting.** There is no `templates` config section. A site config that still has `templates: engine: ...` (any value, including `gotemplate` and values Alloy never supported, such as `jinja`) loads and passes `config.Validate` without error or warning — the key is ignored like any other unknown key — and the site renders with Liquid.
- **Template files.** Layouts, partials and render hooks are Liquid.
  - Layouts and partials: Alloy looks for `<name>.liquid` first, then the bare extension (`<name>.html`, `<name>.json`, ...), and reads both as Liquid. A `.html` layout is never treated as a Go template.
  - Render hooks: `.liquid` only, with no bare-extension fallback. A `layouts/_markup/render-link.html` is not a hook, even when there is no `render-link.liquid`. This is what Liquid sites already get today.
- **Output.** Liquid prints values as written; `| escape` escapes them. `content`, `summary` and other page values reach Liquid as plain strings.
- **Removed with Go templates.** These existed only for Go templates and are gone:
  - the `safeHTML`, `safeCSS`, `safeJS`, `safeURL` and `safeHTMLAttr` filters. Using one gives Liquid's `undefined filter <name>` error, in both the engine and the `RenderTemplate` path, and that error fails the build like any other Liquid error, including in pagination front-matter interpolation (issue #1294, see "Front Matter Interpolation").
  - the trusted-HTML markers (`TrustedHTML`, `MarkTrustedHTML`, `SetTrustMarkers`).
  - `{{% name %}}` / `{{% /name %}}` block shortcodes and the `{{%> name %}}` raw marker. In Markdown, a `{{% ... %}}` line gets no block-tag handling: it is not a shortcode, Goldmark wraps it in a paragraph like other text, and lines after `{{%> ... %}}` are Markdown as usual. From there Liquid treats it like any other text that starts with `{{`.
  - the experimental, never-built plugin engines (`alloy.engine()`), which were selected through `templates.engine`.
- **Kept, though Go-motivated.** Liquid output depends on these, so they stay; changing any of them is separate work: `html.UnescapeString` in permalink and front-matter interpolation, the ordered-map conversion for pagination items and permalinks, the per-page `Summary` copies, and `plainValue` / `isEmptyString` (minus their `TrustedHTML` handling).
- **History stays.** `CHANGELOG.md` and the release notes under `docs/content/releases/` keep their Go mentions.

Tests: `internal/pipeline/liquid_only_test.go`, `internal/template/output_safety_test.go`, the "`{{% %}}` has no special meaning" context in `internal/content/markdown_test.go`, and the `.liquid`-only hook tests under `DiscoverRenderHooks` in `internal/template/liquid_test.go`.

### Liquid library: liquidgo v5 (issues #1363 and #1811)

Alloy uses liquidgo v5 (`github.com/Notifuse/liquidgo/v5`, v5.14.8 or later), which ports Shopify Liquid 5.14. It uses upstream's own module, with no `replace` in `go.mod`, and has its own `assign` tag.

1. **Strict parsing.** Templates are parsed in the library's strict mode. Markup that doesn't parse, such as `{{ | broken_syntax }}`, fails the build, as it did before. The library's default mode (lax) would render it as nothing.
2. **Results follow Shopify's Liquid**, as the library ports it. These results changed from the old fork, and all are corrections:
   - `{{ 0.1 | plus: 0.2 }}` is `0.3`, not `0.30000000000000004`
   - `{{ 14 | divided_by: 3 }}` is `4`: two integers give an integer
   - `{{ "héllo" | size }}` is `5`: `size`, `truncate`, `truncatewords`, `slice` and `capitalize` count characters, not bytes
   - a number from JSON equals the same integer (`{% if n == 100 %}`)
   - `join` with no separator uses a space
   - `contains` on a list compares whole elements
   - `.size` on an object with no `size` key gives its number of keys
   - `case` renders every `when` that matches
   - a `when` matches each of its values, however many: `{% when "docs", "guide", "help" %}`. Before v5.14.8, the values after a second one in quotes were ignored (issue #1811)
   - `date` follows Ruby's `strftime`
   - a tag or an output can span several lines
3. **A `for` loop costs in step with its output.** The library writes output to a buffer. The old fork joined it with `+=`, which copied everything written so far on every addition.
4. **What stays the same:**
   - A plugin shortcode can be used inline in one template and as a block in another.
   - A data file object keeps its file order, and answers `.size`, `.first` and key lookups.
   - A plugin filter or shortcode that fails still fails the build with the plugin's error.
   - Alloy's own filters still take the place of the library's where both define one.
   - `{% include %}` and `{% render %}` still read partials from the layouts directory.

**Alloy's own `assign` tag (issue #1811).** liquidgo's `{% assign %}` walks the whole value to score it, as Ruby's does, with or without a limit. Alloy sets no limit and never reads the score, and a layout that assigns a collection would walk every page of it for every page of the site.

- The tag parses with liquidgo's `tags.NewAssignTag` and sets the same variable in the same scope. It only leaves out the score.
- It's in every environment Alloy builds: the engine's, which partials use too, and the one behind `RenderTemplate`.
- In everything else it's liquidgo's `assign`: the same values, the same scope, the same errors, and a block with nothing but an `assign` still writes nothing.

**Why not a fork.** Before #1811 the library came through a `replace` to `zeroedin/liquidgo`, whose one change was to skip the score. That had two costs:

- `go install github.com/zeroedin/alloy@latest` refuses a module with a `replace` (issue #1804). `go.mod` must have no `replace` and no `exclude`.
- `govulncheck` looks up a replaced module by the replacement's path, so an advisory for `github.com/Notifuse/liquidgo` would not have been reported. A fork with its own module path has the same gap.

The version doesn't change by itself: `go.mod` names it, and `go.sum` holds its checksum. **To update it**, read the library's changes from the old version to the new one as text before running any of it, then run the whole suite. The specs in `assign_tag_test.go` compare Alloy's tag with the library's own, so they fail when an update changes what `assign` does.

Measured on a generated 1,002-page site whose layout assigns `collections.blog` and a sorted `site.pages`, median of 5 builds: 1.2s with the fork, 5.5s with upstream's own tag, 1.2s with upstream and Alloy's tag. The output was identical in all three.

For the move to v5 (issue #1363), measured with a throwaway port, on 1,000-page test sites with the #1360 fix applied. Times are for a title edit, which re-renders every page (rough numbers):

| Site | Old fork | liquidgo v5 |
|---|---|---|
| Plain blog | about 0.2s | about 0.2s |
| A nav that lists every page, in every layout | 15.7s | about 0.5s |
| A layout that assigns a whole collection | 0.22s | 0.59s without the patch, 0.18s with it |

With that port Alloy's whole test suite passed, and Alloy's docs site came out identical, all 61 files.

Tests: `internal/template/liquidgo_v5_test.go`, `internal/template/assign_tag_test.go` and `test/integration/go_install_test.go`.

### Layout Lookup Order

Alloy does not auto-assign layouts based on directory structure or filename. Layout resolution follows an explicit, predictable chain — no `single` vs `list` distinction, no section-type guessing, no filename matching. Both Eleventy and Zola operate the same way — layouts are either explicitly set or use a default fallback.

At each step, Alloy checks for `.liquid` first, then the bare extension.

**When `layout:` is set** (front matter or `_data.yaml` cascade):
1. `layouts/<layout-value>.liquid`, then `layouts/<layout-value>.html` — direct path lookup (value is a path from `layouts/`, e.g., `layout: "article"` → `layouts/article.liquid` or `layouts/article.html`, `layout: "blog/post"` → `layouts/blog/post.liquid` or `layouts/blog/post.html`). Subdirectories are valid — organize layouts however you want.
2. Build error if not found

**A named layout that doesn't exist fails the build (issue #1296).** This applies whether the name comes from front matter, a `_data.yaml` cascade, or is extension-bearing (`layout: "missing.html"`). `Build` and `BuildIncremental` return the resolver's error, `layout "<name>" not found for page "<page>"`, and in `alloy dev` it shows in the error overlay. Before #1296, the build logged a warning and wrote the page without its layout (issue #385). `layout: false` names no layout, so it never fails. A page with no `layout:` at all that finds no candidate is outside this rule.

**Blog-like section** (permalink has date tokens, e.g., `blog: "/:year/:month/:day/:slug/"`):

*Index file (`content/blog/index.html`, no `layout:` set):*
1. `layouts/blog.liquid` (section name from permalink config)
2. `layouts/default.liquid` (fallback)
3. Build error

*Child file (`content/blog/my-post.md`, no `layout:` set):*
1. `layouts/post.liquid` (child of a date-based permalink section)
2. `layouts/default.liquid` (fallback)
3. Build error

**Regular section or standalone pages** (permalink without date tokens, e.g., `docs: "/docs/:slug/"`, or no permalink entry):

*Any file (`content/docs/getting-started.md`, no `layout:` set):*
1. `layouts/default.liquid` (fallback)
2. Build error

**Root-level pages** (`content/about.md`, no `layout:` set):
1. `layouts/default.liquid` (fallback)
2. Build error

The `post.liquid` convention only applies to children of sections with date-based permalink patterns. All other pages resolve through explicit `layout:` or `default.liquid`.

**Format layout chain** — For pages with `outputs: ["html", "json"]` (or any non-HTML format), the format layout chain is the HTML chain above with the format infixed before the `.liquid` extension. One algorithm, one lookup order — there is no separate format resolver. At each step, Alloy tries `<name>.<format>.liquid` first, then `<name>.<format>` (bare extension fallback).

*Blog child (`content/blog/my-post.md`, JSON format, no `layout:` set):*
1. `layouts/post.json.liquid` (date-based section child)
2. `layouts/default.json.liquid` (fallback)
3. Build error

*Blog index (`content/blog/index.html`, XML format, no `layout:` set):*
1. `layouts/blog.xml.liquid` (section name for index page)
2. `layouts/default.xml.liquid` (fallback)
3. Build error

*Regular section (`content/docs/getting-started.md`, JSON format, no `layout:` set):*
1. `layouts/default.json.liquid` (fallback)
2. Build error

`layout: false` suppresses format outputs the same way it suppresses HTML output — the format chain is not consulted.

### Layouts, Partials, Shortcodes

```liquid
<!-- layouts/default.liquid -->
<!DOCTYPE html>
<html>
<head><title>{{ page.title }}</title></head>
<body>
  {% include "partials/header" %}
  {{ content }}
  {% include "partials/footer" %}
</body>
</html>
```

**Layout chaining** — Layouts can reference a parent layout via front matter `layout:` directives. The build pipeline renders inside-out: page content → innermost layout → parent layout → ... → root layout. Each level injects `{{ content }}` from the level below. This enables multi-level composition (e.g., `page → has-toc → base`):

```liquid
<!-- layouts/has-toc.liquid -->
---
layout: "base"
---
<div class="with-toc">
  <aside>{% include "partials/toc" %}</aside>
  <main>{{ content }}</main>
</div>
```

The pipeline strips layout front matter before rendering (it is not output as literal text). Layout front matter is only used for the `layout:` directive — other front matter keys in layouts are ignored.

**Circular layout detection** — Before rendering, `DetectCircularLayouts(layoutsDir)` scans all layout files for parent references and fails the build if a cycle is found (e.g., `a → b → a`). This runs once during Phase 0 validation, not per-page.

**Max depth** — Layout chains are capped at 10 levels. If a chain exceeds this depth without reaching a root layout (one with no `layout:` front matter), the build fails with an error identifying the chain. This prevents infinite loops from malformed layouts that escape cycle detection.

**Partials and includes** — partials resolve from the layouts directory:
- `{% include "partial" %}` and `{% render "partial" %}` for partials. Resolves from the layouts directory, trying `name.liquid`, then `name.html`. Extensionless files are not resolved — a template file without a recognized extension has no clear use case and is almost certainly a mistake (issue #880). **Plugin-registered filters must work in partials** — the same filter dispatch mechanism that applies to content templates and layouts must also apply to included files. If the engine uses template pre-processing (e.g., rewriting novel filter names for dispatch), that pre-processing must also run on partial source before parsing (issue #376).

**Content-relative file inlining** — `{% inline "./path" %}` reads a file relative to the current content file's directory and inserts its raw contents into the output. No template processing — the file is inserted verbatim. This is an Alloy-specific tag, not part of the Liquid spec.

```markdown
<!-- content/about/index.md -->
# About

{% inline "./about-diagram.svg" %}
```

With the directory structure:
```
content/about/
├── index.md
└── about-diagram.svg
```

The SVG markup is inlined directly into the rendered HTML. This is essential for SVGs that need to respond to CSS custom properties (theming) and cannot be loaded as `<img>` tags.

**Path rules:**
- Path must start with `./` or `../` — always relative to the content file's directory
- Absolute paths are a build error
- File not found is a build error (not silent empty output)
- **Path sandboxing** — After resolving the relative path, the result must be within the content root directory. Paths that traverse outside content (e.g., `../../../../etc/passwd`) are a build error. The check: `filepath.Rel(contentRoot, resolvedPath)` must not start with `..`. This allows `../shared.svg` when it stays inside `content/` but blocks escaping to the filesystem. **Fail-closed (issue #932):** If `_contentRoot` is missing or empty in the render context, the tag must return an error rather than silently skipping the sandbox check. The production pipeline always sets both `_contentDir` and `_contentRoot`, but the tag must not rely on that — fail closed.

**Allowed file types** (text-based only):
`.svg`, `.html`, `.htm`, `.txt`, `.css`, `.js`, `.json`, `.xml`, `.toml`, `.yaml`, `.yml`, `.md`

Extension matching is case-insensitive — `.SVG`, `.Png`, etc. are normalized via `strings.ToLower` before checking the text-type allowlist (issue #931).

Binary file types (`.png`, `.jpg`, `.gif`, `.webp`, `.woff2`, `.pdf`, etc.) produce a build error with guidance: `"inline: binary file type .png not supported — use <img> instead"`.

**Future option:** The allowlist is hardcoded for v1. If users need custom text extensions (e.g., `.glsl`, `.webc`), a config-driven allowlist can be added later:
```yaml
inline:
  allow: [".svg", ".html", ".glsl", ".webc"]
```

**Raw insertion** — The inlined content is NOT processed through Markdown or Liquid. No template tag interpretation, no Markdown rendering. The raw file bytes (as UTF-8 text) are inserted at the tag position. This prevents accidental Liquid parsing of content like `{{x}}` in SVG attributes or JavaScript files.

**Registration** — `{% inline %}` is registered via `engine.AddTag("inline", inlineTagFunc)` during engine setup, the same mechanism used for plugin shortcodes. The tag function receives the content file's directory path from the render context to resolve relative paths.

**Scope** — `{% inline %}` is content-scoped: relative paths are always resolved from the current content file's directory via the render context. If `{% inline %}` appears inside a layout while rendering a page, it still resolves against that page's content directory, not the layout file's directory. For layout-relative partials, use `{% include %}` instead.

**Shortcodes** are reusable content snippets that accept arguments and output HTML. They're used in content files to embed rich elements without writing raw HTML.

**Usage in content:**

```liquid
<!-- Liquid — inline shortcode -->
{% youtube "dQw4w9WgXcQ" %}

<!-- Liquid — block shortcode -->
{% callout "warning" %}Don't do this in production.{% endcallout %}
```

**Inline or block is decided where the shortcode is used (issue #1367).** A use is a block when the same template closes it with `{% endname %}`, and inline otherwise. Each template decides for itself, and that includes a partial loaded with `{% render %}` or `{% include %}`: a partial doesn't follow the page that includes it. So a page can use `{% box %}` inline and include a partial that uses `{% box %}…{% endbox %}`, or the other way round, and a partial can use a shortcode the page doesn't use at all. The tags may be written with any spacing Liquid accepts: `{%endbox%}`, `{%-endbox-%}` and `{%   endbox   %}` all close a block. An `{% endname %}` closes the nearest open use of the same name before it, so in `{% box "a" %}x{% box "b" %}y{% endbox %}` the first use is inline and the second a block. A block's body reaches the shortcode as raw text, so a block can't hold another use of the same shortcode. A shortcode inside a `{% raw %}`, `{% comment %}` or `{% doc %}` region is text, not a use. Finding the uses takes work in step with the number of tags in the template. Tests: `internal/template/shortcode_block_test.go`, and `internal/template/shortcode_close_test.go` for regions and growth (issue #1373). Growth is checked two ways: the closer's steps, counted exactly, which can't fail by chance, and parse time as a backstop for code the count doesn't cover (issue #1483).

**Shortcode calling convention (issue #981):**

Shortcodes receive arguments as `[]string` and inner content as `string`. The calling convention defines how arguments are extracted and how empty returns are handled.

**Argument resolution:**
- **Quoted arguments** are literal strings. `{% youtube "dQw4w9WgXcQ" %}` passes `["dQw4w9WgXcQ"]` regardless of template context.
- **Unquoted arguments** resolve as Liquid expressions against the template context. `{% youtube page.videoId %}` evaluates `page.videoId` from the render context and passes the resolved value.
- **Fallback to literal:** If an unquoted Liquid argument does not resolve to any context variable, it is passed as a literal string. This preserves backward compatibility — existing shortcodes using unquoted strings that happen not to match any variable continue to work.
- **Type conversion:** Resolved non-string values (integers, booleans, etc.) are converted to strings via `fmt.Sprint()` before passing to `TagFunc`. The `TagFunc` signature is `func(args []string, content string) string` — all arguments are strings.
- **Mixed arguments:** `{% card "primary" page.size %}` passes `["primary", "large"]` when `page.size` is `"large"` — quoted args stay literal, unquoted args resolve.
- **Implementation:** Three functions in `internal/template/liquid.go` implement the resolution pipeline:
  1. `parseTagTokens(markup) []parsedArg` — tokenizes tag markup into a sequence of `{value, quoted}` tokens, preserving order. Both single and double quotes are recognized as string delimiters.
  2. `resolveTagArgs(tokens, context) []string` — iterates tokens: quoted args pass through as literal strings; unquoted args are resolved via `resolveVariable`.
  3. `resolveVariable(name, context) (interface{}, bool)` — parses the variable name (which may be a dotted path like `page.videoId`) into a `*VariableLookup` via `liquid.VariableLookupParse(name, nil, nil)`, then calls `context.Evaluate(vl)` on the parsed lookup. `TagContext.Evaluate` expects evaluable objects (e.g., `*VariableLookup`), not plain strings — passing a raw string returns the string unchanged, which would bypass variable resolution. If `Evaluate` returns nil, the variable is not found.
  
  `parseTagArgs(markup) []string` is preserved as a thin wrapper over `parseTagTokens` for callers that don't need variable resolution (e.g., the `{% inline %}` tag).

**Empty return behavior:**
- When a `TagFunc` returns `""` (empty string), Liquid emits nothing — no output, no wrapper, no placeholder.
- The Liquid engine must NOT emit `<alloy-shortcode data-tag="name"></alloy-shortcode>` for empty returns. That placeholder was undocumented and leaked internal implementation details into production HTML. It is removed.
- A shortcode that conditionally returns `""` (e.g., a conditional embed) simply produces no output in the rendered page.

#### Raw block shortcode content (issue #1245)

A block shortcode invocation may opt its body out of Markdown processing entirely by adding a `>` modifier immediately after the opening delimiter. The body is then handed to the template engine — and through it to the shortcode function — byte-for-byte as the author wrote it.

```liquid
<!-- Liquid — raw block shortcode -->
{%> helmet %}
<script type="application/ld+json">
  { "@context": "https://schema.org", "name": "A -- B" }
</script>
{% endhelmet %}
```

Without the modifier, Goldmark rewrites that body before the shortcode ever sees it: `--` becomes an en dash, `<` and `&` become entities, indented lines become `<pre><code>`, and under `unsafe: false` the whole `<script>` becomes `<!-- raw HTML omitted -->`.

**The modifier is a property of the call site, not of the shortcode.** The same shortcode is legitimately used raw in one page and Markdown-parsed in another, so the signal cannot live in the shortcode's registration — it lives on the individual invocation.

**Syntax.** The `>` goes immediately after the opening delimiter, on the **open tag only**:

| Open tag | Close tag |
| --- | --- |
| `{%> name args %}` | `{% endname %}` (unchanged) |

The close tag keeps Liquid's native syntax. Only the open tag carries the raw signal.

This shape is chosen because `{%>` still satisfies the `{%` prefix check in the Goldmark tag-line parser, so the open tag is already protected from HTML escaping before any new code runs. Liquid assigns `>` no meaning in this position, so a `>` that reaches Liquid — because the author used it somewhere the translation step does not run — produces a loud, diagnosable `unknown tag` parse error rather than silently corrupted output.

There is no Go-template form: `{{%> name %}}` was removed with Go templates (issue #1285) and is ordinary text.

**Markdown-only feature.** `.html` content files never enter the Goldmark stage, so shortcode bodies in `.html` files already reach the shortcode function unmodified. The `>` modifier is therefore meaningless — not merely unsupported — in `.html` files, and needs no code-level validation or special-casing there: a `{%>` written in an `.html` file reaches the engine verbatim and produces the engine's native parse error. This must be documented as a Markdown-only concept.

This rests on the **Markdown-only Goldmark invariant** (issue #1249), specified under Phase 1 below. The raw block modifier's `.html` contract is only as strong as that invariant: any pipeline path that hands an `.html` body to Goldmark would strip the marker and could hard-fail the build on an unterminated block, both of which this section explicitly says must not happen.

**Block-only.** There is no inline equivalent. The raw signal is recognized only where a block tag is recognized today: the open tag alone on its line, with no other content on that line. `{%> helmet %}body{% endhelmet %}` written inline is not a raw block; it stays an inline tag, the `>` is not stripped, and the engine reports its native error. This is the intended failure mode — the motivating case (wrapping multi-line code-like content) is inherently block-shaped.

**Body capture.** From the line after the open tag to the line before the matching close tag, every line is captured verbatim and emitted verbatim:

- No block-level Markdown parsing — no headings, lists, blockquotes, tables, or fenced code blocks.
- No inline Markdown parsing — no emphasis, links, or inline code.
- No HTML entity escaping — `<`, `>`, `&`, and quotes pass through as typed.
- No typographer substitution — `--`, `...`, and quotes are not smartened.
- Leading indentation is preserved; an indented line does not become a `<pre><code>` block.
- Blank lines are preserved and do not terminate the block.
- Headings inside a raw body are not parsed, so they never appear in the page's table of contents.

**`unsafe: false` does not apply inside a raw body.** The `>` modifier is an explicit, per-invocation opt-in written by the page author, and it overrides `goldmark.unsafe` for that block's body only — a `<script>` in a raw body passes through verbatim even when `unsafe: false` strips raw HTML everywhere else on the page. This is deliberate: the motivating use case is passing script and structured-data content to a shortcode, which `unsafe: false` would otherwise make impossible. It is a documented, intentional hole in HTML sanitization and must be called out as such in the user documentation.

**Matching close tag (depth counting).** The block ends at the close tag that matches its own open tag, tracked by nesting depth:

- Depth starts at 1 when the raw block opens.
- A subsequent line that is *exactly* a same-name open tag — `{% name %}` or `{%> name %}` — increments depth.
- A subsequent line that is *exactly* a same-name close tag — `{% endname %}` — decrements depth. When depth reaches 0 the block ends; that line is the block's close tag, not part of the body.
- Only own-line tags affect depth. A tag sharing its line with other text (`Use {% endhelmet %} to close.`) is body content and is ignored for depth purposes.
- `{{% name %}}` and `{{% /name %}}` lines are not tags; inside a raw block they are body text.
- Whitespace-control variants (`{%- name -%}`, `{%- endname -%}`) participate in depth counting like their plain forms.

A balanced same-name pair inside a raw body therefore nests correctly. An *unbalanced* same-name close tag alone on its own line inside a raw body still ends the block early — the same limitation a fenced code block has with its own fence. Authors documenting a close tag in isolation should keep it inline or use a non-raw block.

**Translation (stripping the `>`).** The `>` is an Alloy-level signal and never reaches Liquid. Stripping happens in the Goldmark extension's output for the raw block node — not as a separate pass over the rendered HTML — so that by the time the pipeline hands the page to Liquid, only native syntax is present. Stripping removes the `>` and normalizes to exactly one space between the delimiter and the tag name, so `{%>helmet %}` and `{%> helmet %}` both yield `{% helmet %}`. Everything else about the open tag — arguments, quoting, whitespace-control dashes — is preserved: `{%> helmet "a b" %}` yields `{% helmet "a b" %}`. The close tag is emitted unchanged.

**Display mode (`goldmark.templateTags: false`).** With template tags disabled, tags are escaped with zero-width spaces and shown to the reader as literal text rather than executed. In this mode the open tag is displayed **as the author typed it, including the `>`** — display mode exists to show template source verbatim, so the characters shown are the characters written. The body is still captured verbatim under this setting; the raw block's parsing behavior does not depend on `templateTags`.

**Unterminated raw block.** A raw block whose depth never returns to 0 before end of file is a build error raised at the Markdown stage, in `RenderMarkdown` — the raw body is not silently swallowed to EOF. The error names the construct, the open tag as written, the 1-based line number of the open tag, and the close tag the author needs:

```text
unterminated raw block shortcode {%> helmet %} opened at line 12: expected {% endhelmet %}
```

`renderPages()` already wraps content-transformation failures with the page path, so the build-level message reads `content transformation: blog/post.md: unterminated raw block shortcode ...`. When nested opens are outstanding, the error reports the outermost open tag. This error is raised in display mode as well, since the parser is shared.

The `markdownify` filter renders through `goldmark.Convert` rather than `RenderMarkdown` and keeps its current lenient behavior — it does not surface this error. That path forces `templateTags: false` and operates on values that have already been through template rendering, so an unterminated raw block cannot reach it from normal content.

**What raw does not protect against.** The modifier governs Markdown only. Once the body reaches the template engine it is treated exactly as a normal block shortcode body is treated today — Liquid re-joins the body's tokens verbatim — but nothing new is done to shield engine-level delimiters, and a shortcode's *output* is still processed by Liquid as it is today. Similarly, `escapeTemplateTagsInCode` is unchanged and still applies: because a raw body is never Markdown-converted, Goldmark never generates `<pre>`/`<code>` from it, so only author-written literal `<pre>`/`<code>` inside a raw body is affected. Neither case is special-cased.

**Applies to any block tag.** The parser cannot distinguish a shortcode from any other block-shaped tag, so `{%>` is recognized on any block tag. The feature is specified and documented for shortcodes; applying it elsewhere (`{%> if x %}`) is undefined but harmless — the body is passed raw and Liquid handles the tag normally.

**Documentation** (`docs/content/templates/shortcodes.md`): the raw modifier must be documented alongside block shortcodes, covering the syntax, that it is a Markdown-only feature (with the explanation that `.html` shortcode bodies are already raw), the `unsafe: false` security note, the depth-counting rule and its unbalanced-close-tag limitation, and that the signal belongs to the call site rather than the shortcode definition.

**Tier 3 (Node plugin):**

Tier 3 plugins are loaded via ESM `import()` — the project **must** have `"type": "module"` in its `package.json`. The bridge sends the plugin's absolute file path to the Node subprocess, which calls `await import(path)` and then `mod.default(alloy)`. Node's module cache ensures each dependency is loaded once, preventing side-effect collisions (e.g., duplicate `customElements.define` calls). CJS (`require()`) is not supported for Tier 3 plugins.

```javascript
// plugins/shortcodes.js
export default function(alloy) {
  alloy.shortcode("youtube", (args) => {
    const id = args[0];
    return `<iframe src="https://www.youtube.com/embed/${id}" frameborder="0" allowfullscreen></iframe>`;
  });

  // Block shortcodes receive inner content
  alloy.shortcode("callout", (args, content) => {
    const type = args[0];
    return `<div class="callout callout--${type}">${content}</div>`;
  });
}
```

**User registration — Tier 2 (in-process plugin):**

Tier 2 shortcodes are pure computation — no filesystem, no network. The simplest path is a plain JS file on embedded QuickJS (no build step). For maximum performance, compile to WASM.

**JS (QuickJS — no build step):**

```javascript
// plugins/shortcodes.js — drop in plugins/, immediately available
export default function(alloy) {
    alloy.shortcode("youtube", (args) => {
        const id = args[0];
        return `<iframe src="https://www.youtube.com/embed/${id}" frameborder="0" allowfullscreen></iframe>`;
    });

    alloy.shortcode("callout", (args, content) => {
        const level = args[0];
        return `<div class="callout callout--${level}">${content}</div>`;
    });
}
```

**Rust (compiled WASM — best performance):**

```rust
// plugins/shortcodes.rs (Rust → .wasm via wasm-pack)
use alloy_plugin::*;

#[alloy_shortcode("youtube")]
fn youtube(args: Vec<&str>) -> String {
    let id = args[0];
    format!(
        r#"<iframe src="https://www.youtube.com/embed/{}" frameborder="0" allowfullscreen></iframe>"#,
        id
    )
}

#[alloy_shortcode("callout")]
fn callout(args: Vec<&str>, content: &str) -> String {
    let level = args[0];
    format!(r#"<div class="callout callout--{}">{}</div>"#, level, content)
}
```

**Go (compiled WASM via TinyGo):**

```go
// plugins/shortcodes.go (Go → .wasm via TinyGo)
package main

import "fmt"

//export register
func register(alloy *Alloy) {
    alloy.Shortcode("youtube", func(args []string) string {
        return fmt.Sprintf(
            `<iframe src="https://www.youtube.com/embed/%s" frameborder="0" allowfullscreen></iframe>`,
            args[0],
        )
    })

    alloy.Shortcode("callout", func(args []string, content string) string {
        return fmt.Sprintf(`<div class="callout callout--%s">%s</div>`, args[0], content)
    })
}
```

JS plugins run on embedded QuickJS (~10-50µs per call). Compiled WASM (Rust, AssemblyScript, TinyGo) runs native WASM instructions (~1-10µs per call). All run in-process via wazero.

The only difference between tiers is execution speed and what capabilities the shortcode needs (filesystem, network, npm packages → Tier 3; pure computation → Tier 2).

---

## 5. Plugin System — Tiered Runtime

### Architecture

Alloy uses a tiered plugin runtime. Plugin authors write in their preferred language. Alloy routes execution to the appropriate tier based on what the plugin needs.

```
┌─────────────────────────────────────────────────┐
│              Alloy Plugin Runtime                │
├─────────────────────────────────────────────────┤
│                                                  │
│  Tier 1: Go Built-in           (~nanoseconds)    │
│  Compiled into binary.                           │
│  url, slugify, date, upcase, downcase, default   │
│                                                  │
│  Tier 2: In-Process Plugins    (~microseconds)   │
│  Sandboxed, no system access. Two flavors:       │
│  • JS plugins — plain .js on embedded QuickJS    │
│  • WASM plugins — .wasm from Rust/AS/TinyGo      │
│  Both run via wazero (pure Go, zero CGo).        │
│                                                  │
│  Tier 3: Node Subprocess       (~milliseconds)   │
│  For plugins needing Node APIs or native addons. │
│  PostCSS/cssnano (npm), Sharp (C++ addon),       │
│  Lit SSR (Node vm module). Opt-in, not default.  │
│                                                  │
└─────────────────────────────────────────────────┘
```

### Plugin Load Order and Conflicts

**Load order**: Plugins are loaded in alphabetical filename order within `plugins/`. Tier 1 (Go built-in) filters are registered first, then Tier 2 (`.js` and `.wasm` files), then Tier 3 (`.js` files with `runtime: "node"`).

**Name conflicts**: If two plugins register the same filter or shortcode name, the last one loaded wins. Alloy logs a warning so the user knows:

```
[alloy] WARN Filter "slugify" registered by plugins/custom-slugify.wasm
        overwrites built-in filter "slugify"
```

**Hook execution order**: Hooks execute by priority (lower runs first), then by alphabetical filename order within the same priority. Default priority is 50. Each hook receives the output of the previous one — they chain, not race. **Hook chain context preservation (issue #1216)**: When hooks chain, the next hook must receive the full payload context (`url`, `path`, `frontMatter`) from the original input — not just the mutable field (`html`/`content`) from the previous hook's return. Context fields are read-only: if a hook returns `{ url: "/mutated/" }`, the chaining layer carries forward the original `url`, not the hook's returned value. **Cross-runtime chains (issue #1219)**: Context injection must handle both `map[string]interface{}` results (from QuickJS) and `*ordered.Map` results (from WASM via `ordered.UnmarshalJSONValue` and Node via `ordered.RewrapValue`). When a WASM or Node hook chains with any other hook, `injectChainContext` must call `om.Set("url", ...)`, `om.Set("path", ...)`, `om.Set("frontMatter", ...)` on the `*ordered.Map` result. The same read-only semantics apply: original context fields overwrite any values the hook returned.

**A hook's return must carry the field it exists to produce (issue #1179).** #1216 carries the *context* fields forward through a chain. Nothing guaranteed the *output* field. On events dispatched through the raw hook chain, where each hook's return becomes the next hook's input, a return that lacked it left the next hook holding `undefined`. Measured on `72b73dd`:

```
earlier hook returns page        → next hook: typeof html = string     keys=frontMatter,html,path,url
earlier hook returns {url}       → next hook: typeof html = undefined  keys=frontMatter,path,url
earlier hook returns nothing     → next hook: TypeError: cannot read property 'html' of null
earlier hook returns a string    → next hook: typeof page = string, typeof html = undefined
```

The failure surfaced in the wrong plugin. The report blamed `01-transforms.js:7`, the *victim*; the cause was an earlier hook. Traced from any single hook's code path the defect looks impossible, which is what an earlier investigation of this issue concluded. Whether it failed at all also depended on position:

```
lone hook returns {url}          → "Built 61 pages": no error, no warning, original html kept
same hook, another hook after it → the *other* plugin crashes
```

A plugin's validity depended on whether an unrelated plugin happened to follow it.

**The rule.** On an in-scope event, each hook's return must be an object, and whenever the pipeline would apply the output field back from that return, the field must be present and a string. Anything else is an error, raised at the hook that returned it, and handled exactly like an error the hook threw: it fails `alloy build`, and on incremental dev rebuilds — where every hook error is already logged as a warning so the dev server stays up — it is logged as a warning and that event's hook results are discarded, the same as today for a throw.

| Return | Result |
|---|---|
| page object with `html` a string, empty `""` included | accepted |
| page object without `html` | build error |
| page object with `html` present but not a string | build error |
| `null`, `undefined`, or no `return` | build error |
| a bare string, number or array | build error |

**When the field is required is decided by the pipeline's own apply-back condition, not by whether the field was sent.** The `html` key is in every in-scope payload regardless of scoping: a hook registered with `pageFields: ["toc"]` still receives it — holding the page's html when another hook on the event asks for `html`, and an empty string when none does (`HookTransformPayload.HTML` has no `omitempty`). So "required if sent" would reject hooks that legitimately do not produce `html`. The field is required exactly when the pipeline would apply it back from the hook's return — the condition it already evaluates:

- `onPageRendered` — `html` is always applied back, so always required.
- `onContentTransformed` — `html` is applied back when the union of the event's `pageFields` scopes wants it (`computeUnionScope`). When any hook on the event asks for `html`, every hook on it must return `html`, including a `toc`-scoped hook, because the chain passes each return to the next hook and the final one is applied back. When no hook asks for `html`, it is not required.

`toc` on `onContentTransformed` is also applied back, but only when present and a list. It stays optional: a return without it leaves the page's TOC unchanged.

**A bare-string return is retired on both events.** It predates the object API and is undocumented. On `onPageRendered` it was already discarded with a warning (*"plugin may need migration to the object API"*), so making it an error changes nothing that worked. On `onContentTransformed` it worked for a lone hook and broke any hook after it — the same position-dependence this rule removes. The migration is one line:

```javascript
// before
return "<p>html</p>";
// after
page.html = "<p>html</p>";
return page;
```

This does not touch filters or shortcodes, which return strings by design, nor any other hook event.

**It applies to every hook, the first, the last and a lone hook alike.** Validating only mid-chain would keep the defect in another form: the same plugin would be valid or invalid depending on what else is installed.

**The error names the plugin that returned the value** — the event, the plugin, the page, and the missing or malformed field. It must not name the next hook in the chain; that misattribution is the defect. For example:

```
plugin hook onPageRendered: plugin "00-first" returned no "html" for /about/ — return the page object (return page;)
```

Wording may vary. Those four elements may not. When the return is not an object at all — a string, array, `null` — there is no field to name; the error names the event, plugin and page and says the hook must return the page object.

**The error must also say which mistake it was (issue #1276).** The rows of the table above are different mistakes with different fixes, so the error reports which one occurred:

| Return | The error says |
|---|---|
| object without `html` | `html` is missing |
| object with `html` that is not a string | `html` is not a string, naming what it is (e.g. a number) |
| not an object | what was returned instead — nothing, a string, a number, an array |

Only a missing `html` may be reported as missing. A runtime that reads an array or a non-string `html` as "no `html`" gives the author the wrong fix; QuickJS did exactly this until #1275, and for a `toc`-only hook an array was not rejected at all.

**The object requirement does not depend on scope.** Only the `html` requirement is conditional. A `toc`-scoped hook on an `onContentTransformed` event where no hook wants `html` may omit `html`, but it must still return an object; a bare string from it is an error. Today that string is applied back as the page's html, silently replacing it.

**In-scope events are the raw-chained ones**, derived from the rule rather than listed as its definition:

| Event | Dispatch | Output field | In scope | Verified on `72b73dd` |
|---|---|---|---|---|
| `onPageRendered` | `RunBatchWithProgress` — raw chain | `html` | yes | next hook gets `typeof html = undefined` |
| `onContentTransformed` | `RunWithTimeout` — raw chain | `html` (+ optional `toc`) | yes | next hook gets `typeof html = undefined` |
| `onFormatRendered` | `RunEachWithTimeout` — payload rebuilt per hook | `content` | **no** | next hook still receives `content` |

`onFormatRendered` is out of scope because its hooks are not chained on each other's returns. `dispatchPostRenderHooks` rebuilds the full payload from Go-side state before every hook, and `extractFormatRenderedContent` keeps the previous `content` when a return lacks it. A malformed return there cannot crash a later hook; it is silently ignored instead. That is a separate inconsistency, noted here rather than changed.

**What this does not change.** Context fields stay read-only and are still restored after every hook (#1216). Errors thrown *inside* a plugin keep their existing handling; this rule governs what a hook returns, not what it throws. The fatal-in-build, warning-in-dev split is unchanged and applies to the new error as it does to a throw.

```javascript
// alloy.hook(event, options, fn)
// options is required — declares what data the hook needs

// Runs first (priority 10) — onPageRendered receives page object, pages/pageFields don't apply
alloy.hook("onPageRendered", { priority: 10 }, transformsFn);

// Runs second (default priority 50)
alloy.hook("onPageRendered", {}, analyticsFn);

// Runs last (priority 100)
alloy.hook("onPageRendered", { priority: 100 }, ssrFn);
```

The `priority` option is available on all lifecycle hooks. Omitting it defaults to 50. The `alloy.on()` alias follows the same signature: `alloy.on(event, options, fn)`.

**Integration test coverage (issue #478)**: The full JS→Go bridge path for hook priority is covered by integration tests in `internal/plugin/wasm_test.go`. These exercise `DiscoverPlugins` → `LoadPlugins` → `registerRuntime` → `RegisterWithOptions` (QuickJS always passes scope JSON, so the scoped path is used). Edge cases covered: explicit priority ordering, default priority (omitted → 50), priority 0 as valid, same-priority preserving registration order, negative priority, and non-integer flooring (`priority: 10.9` → 10).

#### Hook scoping options

The options object is required on `alloy.hook()` and `alloy.on()`. It declares what subset of site data and pages the hook needs. The pipeline uses these declarations to serialize only the requested subset — avoiding full-site serialization on every hook dispatch.

| Option | Type | Default | Description |
|---|---|---|---|
| `priority` | `number` | `50` | Execution order (lower runs first) |
| `data` | `string[]` | `undefined` (skip) | Site data keys to include. `["*"]` = all keys. `undefined`/omitted = no site data. |
| `pages` | `boolean \| string \| object` | `false` | Page filtering mode. `false` = no pages. `true` or `"**"` = all pages. `"/blog/**"` = glob filter. `{ tags: ["component"] }` = taxonomy filter. |
| `pageFields` | `string[]` | `undefined` (all) | Per-page fields to include when pages are requested. `["frontMatter", "url"]` = only those fields. `undefined`/omitted = all fields. `["*"]` = all fields (explicit). |

**Pages option modes**:

| Value | Mode | Serialization |
|---|---|---|
| `false` (default) | Skip | No pages serialized |
| `true` or `"**"` | All | All pages, all requested fields |
| `"/blog/**"` | Glob | Only pages matching the path glob |
| `{ tags: ["component", "form"] }` | Taxonomy | Only pages matching taxonomy terms |

**Taxonomy filtering rules**: Multiple terms within the same taxonomy are OR'd (union) — a page tagged `component` OR `form` matches. Multiple taxonomies are AND'd (intersection) — `{ tags: ["component"], category: ["ui"] }` matches pages tagged `component` AND categorized `ui`. Taxonomy filtering is only available on hooks that fire after taxonomy collection (see hook availability matrix below).

**`addPages` return shape (issue #971)**: `onPagesReady` supports two return shapes for virtual page injection:

| Return shape | Behavior | When to use |
|---|---|---|
| `{ addPages: [...] }` | Appends virtual pages to the existing page set. Existing pages are not modified. | Injection-only — the common case. Pair with `pages: false` to avoid serializing existing pages entirely. |
| `{ pages: [...] }` | Full-array return — entries at indices `>= originalCount` are appended as virtual pages. Changes to the existing entries are ignored: `onPagesReady` can't change a page that's already there (issue #1430). | Injection when the plugin already holds the full array. Requires `pages: true` or a glob filter so the plugin receives existing pages. |

**Return shape dispatch**: The pipeline inspects the top-level keys of the returned map:

- **`addPages` only** → append each entry as a virtual page (same validation as the `pages` path: `path` and `url` required, output-path collision check).
- **`pages` only** → full-array behavior: entries from `originalCount` on are appended, with a `len(returned) >= originalCount` check. Changes to existing entries are ignored (issue #1430).
- **Both `pages` and `addPages`** → build error. The two shapes are mutually exclusive — combining them creates ambiguity about which entries are new.
- **Map with neither key** → build error: `onPagesReady returned unrecognized shape — expected "pages" or "addPages"`. This catches typos and silent data loss from returning the wrong key name.
- **Nil / non-map result** (hook returned nothing) → no-op. Compatible with side-effect-only hooks.
- **Null-valued `pages` key** (e.g., `return payload` echo from a `pages: false` hook where payload is `{pages: null, siteData: {...}}`) → treated as absent. A `null` or `undefined` value for the `pages` key is NOT the full-array return shape — the hook must return a non-null array to trigger the `pages` branch. This ensures side-effect-only hooks that echo the payload back are safe no-ops.

**Send-side optimization**: When `pages: false` is set on all hooks for this event (union scope resolves to `PagesScopeNone`), the pipeline sets the `Pages` field to nil on the serialized payload — only `siteData` is sent. On the wire, `pages` appears as `null` (the `HookPagesReadyPayload` struct tag is `json:"pages"` without `omitempty`). This eliminates the serialization cost of individual page objects. The plugin uses `{ addPages: [...] }` to inject virtual pages without receiving or returning existing pages.

`addPages` is valid regardless of the `pages` scope mode. A plugin with `pages: true` can read existing pages for inspection and return `{ addPages: [...] }` to inject without modifying existing pages. The performance benefit of `addPages` + `pages: false` is that neither send nor return round-trips existing pages.

**Multi-hook semantics**: When multiple hooks register for `onPagesReady`, each hook must receive the canonical `{pages, siteData}` payload — NOT the previous hook's return value. The pipeline invokes hooks one at a time and applies results Go-side between invocations: after each hook's `addPages` or `pages` return is processed (virtual pages appended), the pipeline rebuilds the canonical payload from the updated Go-side page set before invoking the next hook. This differs from the generic `RunWithTimeout` chain (where `current = result`) because `addPages` return shape ≠ payload shape — passing `{addPages: [...]}` as the next hook's input would break it. URL collision checks accumulate across hooks (a virtual page from hook A can collide with one from hook B).

```javascript
alloy.hook('onPagesReady', { data: ["elements"], pages: false }, function(payload) {
  var elements = payload.siteData.elements || [];
  var newPages = [];
  for (var i = 0; i < elements.length; i++) {
    var el = elements[i];
    newPages.push({
      path: 'demos/' + el.slug + '.md',
      url: '/demos/' + el.slug + '/',
      frontMatter: { title: el.name + ' Demo', layout: 'demo', tags: [el.tagName] },
      content: '## ' + el.name + '\n\n' + el.description
    });
  }
  return { addPages: newPages };
});
```

#### Union scope and field visibility

When multiple hooks register for the same event with different `pageFields`, Alloy computes a single broadest-union scope and serializes that union for all hooks on the event. If hook A requests `pageFields: ["html"]` and hook B requests `pageFields: ["toc"]`, both hooks receive pages with `html` AND `toc` populated. The same union logic applies to `data` keys and page filtering modes.

This is a deliberate performance tradeoff: serializing one union payload per event is significantly cheaper than serializing a separate payload per hook. No data is withheld that a hook requested — every hook receives at least what it declared.

**Scoping is not an isolation boundary.** Plugin authors should not rely on `pageFields` or `data` scoping to prevent other plugins from seeing their requested fields. Scoping reduces serialization cost; it does not enforce privacy between plugins. A plugin that requests `pageFields: ["frontMatter"]` may still receive `html`, `toc`, or other fields if another plugin on the same event requested them.

#### Hook availability matrix

Not all page filtering modes are available on all hooks. Two constraints apply:

1. **Pageless hooks** (`onConfig`, `onBeforeValidation`, `onAfterValidation`, `onDataFetched`, `onAssetProcess`, `onBuildComplete`, `onDevServerStart`, `onFileChanged`) do not receive pages — any page scope mode other than `PagesScopeNone` (`pages: false`) produces a validation warning at plugin load time. `pageFields` is meaningless on these hooks (no pages to filter fields from). `data` remains valid — pageless hooks like `onDataFetched` use `{data: ["elements"]}` to request site data in the payload. Omitting the `pages` key (or passing `null`) defaults to `PagesScopeNone`, so `{}` and `{data: [...]}` scopes on pageless hooks do not warn.
2. **Pre-taxonomy hooks** that do receive pages (`onPagesReady`) cannot use taxonomy filtering because taxonomy indices are built during step 10 (`BuildTaxonomies`).

Per-page hooks (`onContentTransformed`, `onPageRendered`, `onFormatRendered`) fire once per page (or once per format body for `onFormatRendered`) with a fixed payload shape — `pages`/`pageFields` scope does not apply (the pipeline already knows which page to serialize). `onPageRendered` receives `{ html, frontMatter, url, path }`, `onContentTransformed` receives `{ html, toc, path, url, frontMatter }`, and `onFormatRendered` receives `{ format, content, url, path, frontMatter }`. Scope options on per-page hooks are limited to `data` (site data subset) and `priority`.

| Hook | Pipeline step | Pages in payload | Glob filter | Taxonomy filter |
|---|:---:|:---:|:---:|:---:|
| `onConfig` | 2 | no | **warning** | **warning** |
| `onBeforeValidation` | 4 | no | **warning** | **warning** |
| `onAfterValidation` | 5 | no | **warning** | **warning** |
| `onDataFetched` | 6 | no | **warning** | **warning** |
| `onPagesReady` | 9 | yes (batch) | yes | **warning** — taxonomy indices not built yet |
| `onContentLoaded` | 11+ | yes (batch) | yes | yes |
| `onDataCascadeReady` | 11+ | yes (batch) | yes | yes |
| `onContentTransformed` | 12+ | yes (per-page) | n/a | n/a |
| `onPageRendered` | 18 | yes (per-page, HTML only) | n/a | n/a |
| `onFormatRendered` | 19 | yes (per-format) | n/a | n/a |
| `onAssetProcess` | 22+ | no (per-asset) | n/a | n/a |
| `onBuildComplete` | 25 | no | n/a | n/a |
| `onDevServerStart` | — | no | n/a | n/a |
| `onFileChanged` | — | no | n/a | n/a |

Explicitly registering a page scope mode (e.g. `pages: true`) on a pageless hook, or a taxonomy filter on a pre-taxonomy hook, produces a validation warning at plugin load time. The build proceeds — it is not a hard error. Omitting the `pages` key defaults to `PagesScopeNone` and does not trigger this warning.

### Tier 1: Go Built-in Filters

Built-in filters covering common SSG needs. Compiled Go functions registered with Liquid (via liquidgo) — fastest possible execution:

- **String**: `upcase`, `downcase`, `capitalize`, `slugify`, `truncate`, `truncatewords`, `strip_html`, `escape`, `replace`, `replace_first`, `split`, `join`, `strip`, `append`, `prepend`, `newline_to_br`, `contains`
- **Date**: `date` (strftime format string, e.g. `{{ page.date | date: "%B %d, %Y" }}`). Powered by `github.com/lestrrat-go/strftime` for full POSIX compliance. Supports all standard directives (`%A` through `%z`, `%%`). Alloy's `DateFormat` implementation overrides liquidgo's native `date` filter. Accepts `time.Time` or string input (parsed from ISO 8601, RFC 3339, `YYYY-MM-DD HH:MM:SS`, `YYYY-MM-DD`). Returns input unchanged when no format argument is provided.
- **Array**: `sort`, `reverse`, `first`, `last`, `limit`, `where`, `group_by`, `size`, `map`, `uniq`, `compact`, `concat`
- **Set operations**: `intersect`, `union`, `complement`
- **URL**: `url` (resolves path relative to baseURL path prefix), `absolute_url` (prepends full baseURL), `url_encode`, `url_decode`
- **Math**: `plus`, `minus`, `times`, `divided_by`, `modulo`, `ceil`, `floor`, `round`, `abs`
- **Content**: `markdownify` — renders a markdown string to HTML using the same goldmark configuration as the main content renderer, driven by the site's `content.markdown` config. Uses a shared goldmark instance, not per-call allocation. Does not run template tag protection (processes already-rendered values). Useful for rendering markdown in front matter fields (`{{ page.description | markdownify }}`), data file values, or any template string containing markdown syntax.
- **Regex**: `findRE`, `replaceRE` (regex match and replace)
- **Data**: `json` (serialize value to JSON, with an optional indent; see "`json` indent argument (issue #1269)" below), `default` (fallback value if nil/empty)
- **Assets**: `cachebust` (content-hash cache busting via query string), `get_hash` (file content digest for SRI)

**`json` indent argument (issue #1269).** `json` is how authors inspect a data file, and on one line a nested file is hard to read. An optional first argument indents the output, with the same rules as the `space` argument of JavaScript's `JSON.stringify` (maintainer decision: a string or a number):

| Argument | Indent |
|---|---|
| none | none: one line, exactly as before |
| a string, such as `"  "` or `"\t"` | the string, cut to its first 10 characters (characters, not bytes) |
| `""` | none |
| a number | that many spaces, cut toward zero (`2.9` is 2) and capped at 10, however large (`1e20` is 10). Any number type works: a Liquid literal, or a value from a data file or a plugin |
| a number below 1, such as `0`, `0.5` or `-3`, or `NaN` | none |
| anything else (`nil`, a bool, a map, a list) | none: the argument is ignored |

Only the first argument is read. With an indent, the layout is Go's standard indented JSON: one value per line, `"key": value` with a space after the colon, and empty `[]` and `{}` kept on one line. Everything else is unchanged:
- **Key order.** A data file object (`*ordered.Map`) keeps file order at every level. Indenting must not lose it.
- **Escaping.** `<`, `>` and `&` inside JSON strings stay escaped as `\u003c`, `\u003e` and `\u0026`, so a data value can't add HTML when the output is printed raw in a Liquid page. The indent is different: it is inserted as written, like any other template text. It comes from the template or the site's own data, not from page content, but an indent such as `<b>` would add that HTML. Use whitespace.
- **Errors.** A value JSON can't encode still returns `{}`.

Usage: `{{ site.data.nav | json: "  " }}` or `{{ site.data.nav | json: 2 }}`. An indent only shows as line breaks inside `<pre>` or a non-HTML output.

**Output safety.** Liquid prints values as written; `| escape` escapes them. There is no automatic escaping and no `safe*` filter family: those existed only for Go templates and were removed with them (issue #1285).

**Filter pipes inside `{% for %}` expressions are not supported.** Standard Liquid's `for` tag parses `limit:` and `offset:` as built-in tag parameters from the raw markup — they are not pipe filters. Writing `{% for x in arr | limit: 5 %}` is silently broken: the template pre-processor rewrites `| limit:` to a `plugin_filter` bridge call, which the `for` tag does not recognize as a `limit:` parameter. The two correct forms are the `for`-tag clause (`{% for x in arr limit: 5 %}`) and the assign-then-loop pattern (`{% assign capped = arr | limit: 5 %}{% for x in capped %}`).

### Tier 2: In-Process Plugins (via wazero)

For custom filters, shortcodes, and data transforms that are pure computation — takes input, returns output, no system access needed. Alloy provides two flavors that both run in-process via **wazero** (pure Go WebAssembly runtime, zero CGo):

| Flavor | Author writes | Runs on | Per-call | Build step |
|---|---|---|---|---|
| **JS plugins** | Plain `.js` files | Embedded QuickJS (shared instance) | ~10-50µs | None — drop in `plugins/` |
| **WASM plugins** | Compiled `.wasm` binaries | Native WASM instructions | ~1-10µs | Compile with language toolchain |

JS plugins are the low-friction path — write JavaScript, drop it in `plugins/`, done. WASM plugins are for authors who need maximum performance or prefer Rust/Go/AssemblyScript.

#### Discovery

Alloy scans `plugins/` at startup and loads by file extension:

```
plugins/
├── word-count.js          # JS → loaded into embedded QuickJS
├── custom-slugify.wasm    # WASM → loaded directly into wazero
└── css-minifier.js        # .js with npm imports? → picked up by Node bridge (Tier 3)
```

No config needed — drop a file in `plugins/` and it's active. To disable a plugin, remove or rename the file.

**JS vs Node disambiguation**: A `.js` file in `plugins/` runs on embedded QuickJS (Tier 2) by default. If the plugin uses Node-specific APIs (`fs`, `child_process`, `net`) or npm imports, it must export `{ runtime: "node" }` to signal that it needs the Tier 3 Node bridge instead:

```javascript
// plugins/css-minifier.js — needs npm packages, runs on Node (Tier 3)
export const runtime = "node";
import postcss from 'postcss';
// ...
```

Without this marker, `.js` plugins run sandboxed on QuickJS.

#### JS Plugins (QuickJS)

Alloy embeds a single QuickJS instance (compiled to WASM, running on wazero). Plain `.js` files are evaluated in this shared context at startup. ~10-50ms one-time startup cost, ~2-4MB memory.

```javascript
// plugins/word-count.js — drop in plugins/, immediately available
export default function(alloy) {
    alloy.filter("wordCount", (content) => {
        return content.split(/\s+/).filter(w => w.length > 0).length;
    });

    alloy.shortcode("youtube", (args) => {
        const id = args[0];
        return `<iframe src="https://www.youtube.com/embed/${id}" frameborder="0" allowfullscreen></iframe>`;
    });
}
```

Now `{{ page.content | wordCount }}` and `{% youtube "dQw4w9WgXcQ" %}` work in templates. No compilation, no config.

**Plugin filters receive and return values (issue #1366).** A plugin filter gets its input, and gives back its result, as JavaScript values, on QuickJS exactly as on Node:

- **Input:** a string, number or boolean arrives as it is. An integer too big for 32 bits keeps its value, up to 2^53 (`9007199254740992`) either way: past that, a JavaScript number can't hold every integer, so a larger one is rounded to the nearest it can hold (`9007199254740993` arrives as `9007199254740992`), on both runtimes, whether it is passed alone or inside a list or map. A list arrives as an array, and a map, a data file object or front matter object as an object. Values inside them are converted the same way. A date arrives as text in RFC 3339 form (`2024-01-02T00:00:00Z`). A data file object's keys keep their file order, except keys that look like array indexes (`"2"`, `"10"`): JavaScript always lists those first, in numeric order, on both runtimes.
- **Result:** a returned array comes back to the template as a list, and a returned object as an object the template can read by key and loop over. A returned object's own keys win: if it has a `size` or `first` key, `{{ o.size }}` and `{{ o.first }}` give those values, as on Node, not the key count or first pair that a data file object gives. A returned object keeps its key order, on both runtimes (on Node since issue #1374). A string, number or boolean comes back as it is.
- In both directions a value crosses as JSON does, as for Node filters and filter arguments: a function or `undefined` is dropped from an object, and becomes `null` in an array. A value with a `toJSON` method crosses as what that method returns, so the object and array rules above apply to what JSON makes of a result, not to its JavaScript type: a returned `Date` comes back as text (`1970-01-01T00:00:00.000Z`), and an object whose `toJSON` returns `5` comes back as `5`, on both runtimes.
- **Every call, the first included.** This holds for every call a runtime makes, including its first, and each call's result is its own: a filter that returns text after one that returned an object gives its text (issue #1382).

So `alloy.filter("keys", (o) => Object.keys(o))` makes `{{ site.data.nav | keys | join: ", " }}` give the keys in file order (array-index-like keys first, as above), on either runtime. Before #1366 a QuickJS filter received anything but a string, number or boolean as Go's debug text, and an array or object it returned came back as text. Tests: `internal/pipeline/filter_values_test.go`.

**Site data access** — Plugins can access global data from `data/` files via `alloy.data`:

```javascript
// plugins/status-tag.js
export default function(alloy) {
    alloy.shortcode("statusTag", (args) => {
        const key = args[0];
        const legend = alloy.data.statusLegend;  // from data/statusLegend.yaml
        const entry = legend[key];
        return `<rh-tag color="${entry.color}" icon="${entry.icon}">${entry.pretty}</rh-tag>`;
    });
}
```

`alloy.data` is a read-only snapshot of `site.data` injected into the QuickJS context after data files are loaded. It's the same data available in templates as `site.data.*`. The data is JSON-serialized from Go and parsed in JS — complex types (maps, arrays, strings, numbers, booleans) are preserved. Changes to `alloy.data` inside a plugin do not affect other plugins or the template data cascade.

**Important:** `alloy.data` is set after plugin files are evaluated. Access it inside filter, shortcode, and hook functions — not at the top level of your plugin file. Top-level `alloy.data` access during eval will be `undefined`.

**Modifying data:** `alloy.data` is read-only — mutations within JS don't propagate back to Go or affect templates. To add or modify data that templates see, use hooks like `onDataFetched` or `onAfterValidation` which receive the data, let you modify it, and return it to the pipeline. See "Data mutation via hooks" in the Lifecycle Events section.

**A Node plugin reads site data as `alloy.data` (issue #1509).** A Node plugin gets `alloy.data` too: the data templates read as `site.data`, as a plugin without Node gets it. Before #1509 it was `undefined` in a Node plugin, since `NodeRuntime.SetSiteData` did nothing.

- **Where it works.** Inside filters, shortcodes and hooks, in every Node process Alloy runs the plugin in. A data source runs before the site data exists, so it doesn't see `alloy.data`, as without Node. A build runs `onPageRendered` on a pool of Node processes that start while the site loads, so a process that is ready after the data is set gets it too.
- **What it holds.** What the pipeline last set: the data files and sources, with what `onDataFetched` hooks changed. A key the data doesn't have reads as `undefined`. While the plugin loads, `alloy.data` itself is `undefined`, as without Node.
- **It stays current.** `alloy dev` sets the data again after a data file changes, and every Node process gets the new data. A restart asked for by `onFileChanged` (`restart: true`) starts a new Node process, which gets the data too.
- **It is frozen at every level.** Adding a key, changing a nested value or adding to a nested list throws a `TypeError`, and the data stays as it was. A plugin runs in several Node processes, so a change that went through would show on some pages and not on others.

Why `alloy.data` and not a call such as `alloy.getData("key")`, which #1509 first proposed: both were built as throwaway prototypes and measured, with 838 hook calls on 4 Node processes.

| Site data | What the hook reads on every page | `alloy.data` | `getData` | `getData`, plugin keeps its own copy |
|---|---|---|---|---|
| 145 KB | nothing | 0.03s | 0.03s | |
| 145 KB | a 15 KB key | 0.03s | 0.08s | |
| 1 MB | a 15 KB key | 0.05s | 0.07s | |
| 1 MB | a 500 KB key | 0.16s | 0.97s | 0.13s |
| 10 MB | nothing | 0.81s | 0.03s | |
| 10 MB | a 15 KB key | 0.71s | 0.08s | |
| 10 MB | a 5 MB key | 2.4s | 22.3s | 1.7s |

`alloy.data` costs a fixed amount set by the size of the data, and reads are free after that. `getData` costs nothing until it is called, and then by the size of the key on every call, unless the plugin keeps the result. Up to about 1 MB of data the difference is too small to decide it, and `alloy.data` is one way to read data for every kind of JS plugin, with no `await`. `getData` is better for very large data that a plugin reads little of, and it can be added later without breaking anything.

Known limits, the same as without Node unless noted:
- A change an `onAfterValidation` hook makes to the data isn't in `alloy.data`: the data is set before that hook runs.
- Without Node, only the top level of `alloy.data` is frozen. A change to a nested value goes through there and later calls see it.
- If setting the data fails, Alloy logs a warning and goes on, with and without Node. That happens when the data holds a value JSON can't carry, such as `.nan` or `.inf` from a YAML data file, or when a Node process dies before it gets the data. When the data can't be carried, plugins keep what they had: nothing in a build, the previous data in `alloy dev`. A plugin that then reads a key of `alloy.data` it doesn't have fails on that call, so the build still fails, with a less clear error. Failing the build at once would change every kind of plugin, so #1509 leaves it.
- With 10 MB of data, each Node process holds about 45 MB more memory.
- About two thirds of the 0.7s it takes to send 10 MB is the bridge's input buffering, which copies everything received so far each time more arrives. That is not specified here.

Tests: `internal/plugin/node_site_data_test.go` and `test/integration/node_site_data_test.go`.

#### WASM Plugins (Compiled)

For maximum performance, plugin authors can compile to native WASM instructions. These run ~5-10x faster than QuickJS-interpreted JS — worth it for plugins called thousands of times per build (e.g., a filter applied to every page).

| Language | Compiler | Build command |
|---|---|---|
| AssemblyScript | asc | `asc src/word-count.ts -o plugins/word-count.wasm --runtime stub --use abort=` |
| Rust | rustc | `cargo build --target wasm32-unknown-unknown --release` |
| Go | TinyGo | `tinygo build -o plugins/word-count.wasm -target wasm-unknown .` |

#### WASM Calling Convention (ABI)

WASM modules operate on linear memory — they cannot access Go's heap directly. All data exchange happens through the module's own memory via a packed pointer/length convention using a single `i64` return value:

**Required exports:**

```text
alloc(size i32) -> ptr i32              # Allocate memory for host to write input
filter(ptr i32, len i32) -> packed i64  # String filter: read input at ptr, return packed result
```

**Packed i64 return convention:** All data-returning exports pack the result pointer and length into a single `i64` value: `result = (ptr << 32) | len`. The host unpacks as `ptr = uint32(result >> 32)`, `len = uint32(result & 0xFFFFFFFF)`. This convention is used because the multi-value return form `(result i32 i32)` is not producible by modern toolchains — Rust ≥ 1.82 lowered aggregate returns through sret, TinyGo does the same, and AssemblyScript cannot express tuple returns at the source level. The packed `i64` form is naturally emitted by all three toolchains (`-> u64` in Rust, `uint64` in TinyGo, `u64` in AssemblyScript) without special flags.

**Calling sequence (host → WASM):**

1. Host calls `alloc(inputLen)` to get a safe write offset in WASM memory
2. Host writes input bytes to WASM memory at the returned pointer
3. Host calls `filter(ptr, len)` — WASM reads input, processes, writes result
4. WASM returns a packed `i64` — host unpacks `ptr = result >> 32`, `len = result & 0xFFFFFFFF`, reads result bytes from WASM memory

The `alloc` export is required to avoid writing at hardcoded memory offsets that could collide with the module's data section, stack, or heap. Modules compiled with Rust, TinyGo, or AssemblyScript can implement `alloc` as a simple bump allocator or delegate to their runtime's allocator.

**Data format per export:**
- **`filter`**: Input and output are raw UTF-8 strings. The filter receives the value to transform and returns the transformed value.
- **`shortcode`**: Input is a JSON object: `{ "name": "youtube", "args": ["abc123"], "content": "" }`. Output is a UTF-8 HTML string.
- **`hook`**: Input is a JSON payload (shape depends on the hook — see Lifecycle Events). Output is the modified JSON payload.

**Error handling:** If any export returns a packed `0` (equivalent to `ptr=0, len=0`), the host treats it as a plugin execution error and propagates the failure according to the normal pipeline error policy (build aborts in `alloy build`/`alloy serve`, error overlay in `alloy dev`). If the module exports `last_error()`, the host reads and surfaces the error details. No silent fallback to original input — consistent with the error handling policy in §2.

**Load-time signature validation:** During `LoadModule`, after module instantiation, the host inspects the signature of every data-returning export (`filter`, `shortcode`, `hook`, `hooks`, `last_error`) via `fn.Definition().ResultTypes()`. The expected signature for exports that take input is `(param i32 i32) (result i64)`, and for zero-arg exports (`hooks`, `last_error`) is `() (result i64)`. If an export has the wrong signature — e.g., the old multi-value form `(result i32 i32)`, the sret form `(param i32 i32 i32) -> ()`, or any other non-conforming shape — `LoadModule` must return an error with a diagnostic naming the export and its actual signature, and suggesting the packed `i64` convention.

**`CallExport` requires arguments:** `CallExport(name, args...)` requires at least one argument. All production callers route through `CallFilter`, which always provides input. Zero-arg exports (`hooks()`, `last_error()`) are called directly on the wazero API by `discoverHooks` and the error-reading paths, not through `CallExport`.

**Optional exports:**

```text
shortcode(ptr i32, len i32) -> packed i64  # Shortcode: input is JSON { name, args, content }
hooks() -> packed i64                      # Hook discovery: returns JSON array of strings or registration objects
hook(ptr i32, len i32) -> packed i64       # Hook execution: input is JSON payload with event name
last_error() -> packed i64                 # Error details; host calls after any export returns packed 0
```

**Hook discovery and execution:** The `hooks` export is called once during `LoadModule` (no input arguments, same pattern as `last_error`). It returns a packed `i64` that the host unpacks to locate a JSON array of hook registrations — elements can be plain strings (backward compat) or objects with metadata (e.g., `["onBuildComplete", {"name": "onContentTransformed", "priority": 10, "pages": "blog/**", "data": ["navigation"]}]`). String elements default to priority 50, nil scope. Object elements require a `name` field (string); `priority` (int, default 50) and scope fields (`pages`, `data`, `pageFields`) are optional and parsed via `parseScopeMap()`. If no `hooks` export exists, the module has no hooks. The `hook` export receives a JSON object with an `"event"` key containing the hook name. **Payload wrapping:** When the hook payload is a map/object (e.g., `onContentTransformed` with `{html, toc, path, ...}` or `onPageRendered` with `{html, frontMatter, url, path}`), the `"event"` key is merged into it: `{"event": "onContentTransformed", "html": "<p>test</p>", ...}`. When the payload is a primitive (e.g., a raw string), it is wrapped: `{"event": "hookName", "payload": "..."}`. The module dispatches internally by event name and returns the (possibly modified) payload JSON. The host strips the `"event"` key before applying changes.

**Hook error handling:** The packed `0` error convention applies to both `hooks()` and `hook()` exports — if either returns packed `0`, the host checks `last_error()` and surfaces the error. Additionally: (1) If `hooks()` returns data that is not a valid JSON array (malformed JSON, a non-array JSON value), `LoadModule` must return an error — do not silently treat the module as hook-less. (2) If an object element in the array is missing the required `name` field or has a non-string `name`, `LoadModule` must return an error mentioning "name". (3) If an array element is neither a string nor an object (e.g., a number, boolean, or null), `LoadModule` must return an error — only strings and objects are valid hook registrations. (4) If `hook()` returns a valid packed `i64` (non-zero) but the bytes are not valid JSON, `CallHook` must return an error — do not silently fall back to the original payload.

#### Sandboxing

Both JS and WASM plugins run in isolated memory spaces via wazero. They cannot access the filesystem, network, or any system resources unless explicitly granted by Alloy. Safe to run untrusted community plugins.

#### Error Surfacing

Tier 2 plugins run through multiple layers (Go → wazero → QuickJS → user code for JS plugins, Go → wazero → WASM for compiled plugins). Errors must be translated into clear, actionable messages for the user — not raw stack traces from the WASM runtime. Alloy must:
- Map QuickJS errors back to the plugin filename and line number
- Include the filter/shortcode name and input value that caused the failure
- Surface WASM trap messages (out of bounds, unreachable) with the plugin name and which call triggered it
- In dev mode, display plugin errors in the browser error overlay alongside template and content errors

#### Warning Propagation via EvalWarner

Runtimes that collect non-fatal warnings during plugin evaluation (duplicate hook registrations, deprecated API usage) implement the `EvalWarner` interface (`EvalWarnings() []string`). When `registerRuntime` processes a runtime, it checks for `EvalWarner` and forwards all accumulated warnings to `HookRegistry.Warnings()` with a `"plugin <name>: "` prefix. This surfaces runtime-level warnings through the same `HookRegistry.Warnings()` API used for timeout warnings, giving the build pipeline a single warning channel. Both QuickJS and Node runtimes implement `EvalWarner`; WASM runtimes surface errors through the trap/`last_error()` mechanism instead.

#### Hook Serialization Boundary — Type Preservation

When hook payloads pass through the plugin serialization boundary (QuickJS VM or Node subprocess), JSON round-trip strips Go-specific types. In particular, `*ordered.Map` values (from JSON data files) become `map[string]interface{}`, losing insertion-order iteration (`Each()`) and property access (`LiquidMethodMissing()`). The host must deserialize hook return values through `ordered.UnmarshalJSONValue` (not standard `json.Unmarshal`) so JSON objects are restored as `*ordered.Map`. This applies to all runtimes (QuickJS, Node, WASM) at their respective deserialization points. Without this, any hook that returns structured data (e.g., `onDataFetched` returning the full `siteData`) silently destroys ordered map types for all keys — even those the plugin did not modify.

**Node keeps key order too (issue #1374).** Every object a Node plugin gives back keeps its keys in the order JavaScript gives them, at every level, as on QuickJS:

- **Hooks**, called one at a time (`CallHook`) or in parallel on the worker pool (`BatchCallHook`). The result is an `*ordered.Map`. Data that passes through a hook unchanged keeps file order, and an object the hook builds, under an existing key or a new one, keeps the order the hook set its keys in.
- **Data sources** (`alloy.source`). An object, and each object in a returned list, is an `*ordered.Map`, as data file objects are, so `site.data.<as>` loops in the order the source returned. Its own keys win, as a filter result's do: if it has a `size` or `first` key, `{{ site.data.<as>.size }}` and `.first` give those values. A later build that reads the source back from its cache (`cache: N`) gives the same: the same key order and the same own keys (issue #1392). REST sources share that cache and are not part of this rule: they give a Go map, fresh or cached, as before. After a data hook, see "What `.size` and `.first` give after a data hook" (issue #1396).
- **Filters.** A returned object keeps its order. Its own keys still win: if it has a `size` or `first` key, `{{ o.size }}` and `{{ o.first }}` give those values, as for any plugin filter result (issue #1366).

**One exception: a split body field comes last (issues #1389, #1392).** The bridge between Alloy and Node can send an `html` or `content` string apart from the rest of a hook's message (split-body framing, issue #1181). It can do this for any Node hook, in both directions; which field it splits, if any, is the framing's rule, not this spec's. When it splits a field, that field comes last among the object's keys: in what the hook receives, where `Object.keys` lists it last, and in the result Alloy reads back. A field the bridge doesn't split, such as an empty `html`, keeps its place. In the result Alloy reads back, every other key keeps its order. In what the hook receives, a page's other keys come sorted by name when a field is split out (`frontMatter, path, url, html`), as before issue #1374: this rule covers what Node gives back, not the order of the page Alloy sends. Every value is the same either way. Alloy reads hook results by key name, so its output never depends on this order. Keeping the split field in place would mean changing the framing in both directions, so the spec doesn't require it.

Only these results change. The other replies from the Node bridge, such as the reply to loading a plugin, which lists its filters, sources and hook options, are read as they are today.

**`onAfterValidation` keeps key order too (issue #1401).** What `onAfterValidation` returns in `cascade` is written back into `site.data` with every object's keys in order, as `onDataFetched`'s result is, on QuickJS and Node:

- A data file's object keeps file order, at every depth, including objects in a list.
- A source's object keeps the order the source returned.
- An object the hook builds keeps the order the hook set its keys in. As in any JavaScript object, array-index keys (whole numbers from `0` to `4294967294`, such as `"2"` and `"10"`) come first, in numeric order, whatever order the hook set them in. Larger numbers, such as `"4294967295"`, keep the hook's order like any other key.

The rule covers the objects inside `site.data`, at any depth. It doesn't cover `site.data`'s own top-level keys: `{% for pair in site.data %}` loops over them in name order, with or without either data hook, as before #1401.

Before #1401, Alloy read the returned cascade as Go maps, which have no order, so every object in `site.data` looped in sorted order after the hook, even when the hook returned the cascade unchanged. Only key order changes: every value is the same.

Tests: `internal/pipeline/after_validation_key_order_test.go`.

Before, each of these results was decoded into a Go map, which has no order: hooks and sources gave a random order, different on each build, and filters gave sorted order.

Tests: `internal/plugin/node_key_order_test.go` (hooks, including the worker pool), `internal/pipeline/node_key_order_test.go` (what templates see, with guards on QuickJS and on a filter result's own keys, a page hook result that carries `html` keeping its other fields, issue #1387, and a source's own keys and a plugin source read back from its cache, issue #1392), and "CallSource invokes the registered source handler" in `internal/plugin/node_test.go`, which now expects `*ordered.Map` objects.

### Tier 3: Node Subprocess (opt-in)

For plugins that need Node-specific capabilities:
- **Node APIs**: `fs`, `child_process`, `vm`, `net`
- **Native addons**: C++ bindings via N-API (Sharp)
- **npm packages** that depend on the above

**Bring your own Node.** Alloy does not ship Node.js, manage `package.json`, or run `npm install`. The user is responsible for their Node version, dependencies, and package management. Alloy spawns whatever `node` is in PATH. If Node plugins exist but `node` is not found, the build fails with a clear error.

**Module resolution**: The bridge script is written to the project's `.alloy/` folder (not a temp directory) and the Node subprocess runs with `cwd` set to the project root. This ensures both ESM `import()` (which resolves relative to the importing module's URL) and CJS `require()` (which resolves relative to `cwd`) find packages in the project's `node_modules/`. Plugins can use any installed npm package — `@lit-labs/ssr`, `postcss`, `sharp`, etc. — without special configuration. The user installs packages with `npm install` in the project root, and plugins import them normally.

**Each bridge runs its own copy of the bridge script (issue #1450).** A worker pool runs several Node bridges in one project, and they start at the same time. So each bridge writes its own script file, `.alloy/bridge-<random>.mjs`, runs it, and deletes only that file when it stops. No other bridge writes or deletes it. With one shared file, starting a bridge rewrote the file while another bridge's Node was loading it: Node read an empty or cut-off file and exited, and the next write to it failed with "broken pipe". Stopping a bridge also deleted the file while another bridge still needed it. A crash can leave a bridge's file behind; like everything in `.alloy/`, it's safe to delete.

**Security: Tier 3 plugins run with the same permissions as the user.** They have full access to the filesystem, network, and environment variables. A plugin can read files, make HTTP requests, or spawn child processes — there is no sandbox. This is the same trust model used by 11ty, Jekyll, and every other plugin-based SSG: installing a plugin is an explicit statement of trust. Only install plugins you have reviewed or that come from trusted sources.

Alloy scans `plugins/` for `.js` and `.ts` files that export `runtime: "node"`. If any are found, it spawns subprocess workers that load all of them. If none are found, no Node process is started — zero overhead. Communicates via stdin/stdout using length-prefixed JSON-RPC (LSP-style framing). Plugin stderr is connected to Alloy's own stderr — plugin `console.log`, `console.warn`, and `process.stdout.write` (patched to stderr by the bridge) output appears in the user's terminal alongside Alloy's build output. No log file is created.

**Worker pool for per-page hooks (issue #491)**: For hooks that fire per page (`onPageRendered`, `onContentTransformed`, `onFormatRendered`), Alloy distributes pages across multiple subprocess workers. Each worker loads the same plugins and processes a contiguous chunk of pages. This parallelizes the single largest build cost — SSR and HTML transforms.

```yaml
plugins:
  workers: auto    # default — auto-scale based on CPU count
  # workers: 4    # explicit override
```

Auto-scaling: `min(runtime.NumCPU() / 2, 8)` with a floor of 2. `/2` because workers compete with Go's own goroutines. Cap at 8 to avoid IPC overhead diminishing returns. Workers are spawned async during pipeline init and shut down after the build completes. Only Tier 3 (subprocess) runtimes use the pool — Tier 2 (QuickJS/WASM) runs in-process.

**Unified Runtime interface**: Node plugins implement the same `Runtime` interface as Tier 2 plugins (QuickJS and WASM). `Registry.LoadPlugins()` treats all tiers identically — it iterates `RegisteredFilters`, `RegisteredShortcodes`, and `RegisteredHooks` from each runtime and bridges them to the template engine and `HookRegistry`. The `NodeRuntime` implementation routes these calls over JSON-RPC to the subprocess. The pipeline (via `Registry.LoadPlugins`) never knows whether a filter, shortcode, or hook is running in-process or in a subprocess.

```
┌──────────┐  Length-prefixed JSON / stdin+stdout  ┌──────────────┐
│  Alloy   │ ◄───────────────────────────────────► │  Node Runner  │
│  (Go)    │                                       │  (child proc) │
└──────────┘       stderr → terminal (Alloy stderr) └──────────────┘
```

**Plugin API (Node side)**:

```javascript
// plugins/css-minifier.js — uses PostCSS + cssnano (npm packages)
import postcss from 'postcss';
import cssnano from 'cssnano';

export default function(alloy) {
  alloy.on("onAssetProcess", {}, async (file) => {
    if (file.path.endsWith('.css')) {
      const result = await postcss([cssnano]).process(file.content, { from: file.path });
      return { ...file, content: result.css };
    }
    return file;
  });
}
```

**Stdout isolation (issue #968)**: The bridge script patches `process.stdout.write` at startup, before any plugin code runs, to redirect all writes to `process.stderr`. The bridge holds the only reference to the real `process.stdout.write` and uses it exclusively for sending protocol frames via `sendMessage`. This prevents high-level stdout and console writes from plugin code — including npm dependencies that call `process.stdout.write` directly (progress bars, debug logging, etc.) — from injecting non-protocol bytes into the stdout channel and desyncing the frame reader. The existing `console.log/warn/info/debug` patches (which redirect to `process.stderr.write`) remain in place for formatting convenience but are no longer the sole line of defense. **Known limitation**: child processes spawned by a plugin with inherited stdio can still write to the real stdout fd. In-process code can also bypass the patch via fd-level writes — `require('fs').writeSync(1, 'junk')` or `new net.Socket({fd:1}).write(...)` — since the patch only intercepts the high-level `process.stdout.write` method. Both vectors share the same root cause (fd-level writes bypass the JS-level patch) and the same fix: a channel change to Unix sockets / named pipes, tracked under #490.

**Malformed frame diagnostic (issue #968)**: When the Go-side frame reader encounters non-frame bytes on stdout (i.e., bytes that don't start with `Content-Length:`), the error message must include a bounded snippet of the offending bytes and name stdout pollution as the likely cause. Example: `plugin bridge protocol error: expected Content-Length header, got "some debug output..." — a plugin or one of its dependencies wrote non-protocol output to stdout`. This applies to both `DecodeMessage` and the inline frame reader in `NodeBridge.Send`. No resync or recovery is attempted — fail loudly with an actionable pointer.

**Message protocol** — length-prefixed JSON over stdin/stdout (LSP-style):

Each message is framed with a `Content-Length` header followed by `\r\n\r\n` and the JSON body. This avoids the newline-delimited JSON problem where HTML payloads containing literal newlines would break the framing. Plugin `console.log` output goes to stderr (the user's terminal), keeping stdout clean for the protocol.

```
Content-Length: 82\r\n
\r\n
{"id": 1, "type": "hook", "name": "onContentTransformed", "payload": [...]}
```

**Message types:**

```json
// Go → Node: Event hook
{"id": 1, "type": "hook", "name": "onContentTransformed", "payload": [...]}

// Node → Go: Response
{"id": 1, "result": [...]}

// Go → Node: Filter call (proxy for Node-registered filters)
{"id": 3, "type": "filter", "name": "customFilter", "input": "value"}

// Node → Go: Filter response
{"id": 3, "result": "transformed value"}
```

**Node IPC binary framing (issue #1181)**: Hook messages carrying per-page payloads with large HTML/content fields (`onPageRendered`, `onFormatRendered`, `onContentTransformed`) use split-body framing to avoid JSON-encoding the large string field. Instead of embedding ~800KB of HTML inside a JSON envelope (requiring JSON escaping on encode and unescaping on decode on both Go and Node sides), the large field is stripped from the JSON body and sent as raw bytes after it, described by additional headers:

```
Content-Length: 200\r\n
X-Body-Length: 800000\r\n
X-Body-Field: html\r\n
\r\n
{"id":1,"type":"hook","name":"onPageRendered","payload":{"frontMatter":{"title":"T"},"url":"/","path":"index.md"}}<raw 800KB HTML bytes>
```

`Content-Length` gives the JSON body size. `X-Body-Length` gives the raw body size. `X-Body-Field` names the field to inject the raw bytes into (`html` or `content`). The JSON body contains all fields except the split field. The raw bytes follow the JSON body immediately with no separator.

**Outbound (Go→Node)**: `EncodeMessage` detects hook messages (`msg.Type == "hook"`) with payload types `HookRenderedPayload` (html), `HookFormatRenderedPayload` (content), `HookTransformPayload` (html), or `map[string]interface{}` containing an `html` or `content` string key (chained hook results). For these, the large field is stripped from the JSON and appended as raw bytes with split-body headers. When a map payload contains both `html` and `content` keys, `html` takes priority (it is the larger field in the common case). Empty split fields (zero-length string) fall back to single-header format — `X-Body-Length: 0` has no performance benefit. Non-hook messages and hook messages without these payload types use the existing single-header format. `EncodeMessage` must not mutate the caller's map — it works on a shallow copy.

**Inbound (Node→Go)**: `DecodeMessage` and `NodeBridge.Send`'s response reader parse the header block for `X-Body-Length` and `X-Body-Field`. If present, after reading the JSON body (`Content-Length` bytes), they read `X-Body-Length` additional bytes and inject them into the Result map under the `X-Body-Field` key. When `DecodeMessage` processes an outbound-encoded frame (no Result, Payload is a map), the split field is injected back into the Payload map — this preserves round-trip fidelity.

**Error handling (issues #1194)**: Both `DecodeMessage` and `Send` validate split-body headers: (1) `Content-Length` exceeding available bytes returns an error with available-vs-requested byte counts. (2) Negative `X-Body-Length` is rejected (not silently accepted — `strconv.Atoi("-1")` succeeds, so explicit `< 0` checks are required). (3) `X-Body-Length` present without `X-Body-Field` returns an error identifying the missing header. (4) Stdout pollution in `key: value` format (e.g., `debug: loading plugin`) is rejected by the first-line `Content-Length:` prefix check — without this, `SplitN(line, ": ", 2)` would silently accept arbitrary `key: value` lines as headers.

**Node bridge.js**: The `process.stdin` parser reads multi-header frames, injecting the raw body into `msg.payload[bodyField]`. `sendMessage` strips `html`/`content` string fields from hook results and sends them as raw bytes with split-body headers.

**Backward compatibility**: The multi-header parser handles both single-header and multi-header frames — messages without `X-Body-Length` parse identically to before. The malformed frame diagnostic (non-`Content-Length` data on the first line triggers the stdout pollution error) is unchanged.

**A Node per-page hook's reply leaves front matter out (issue #1508).** On `onPageRendered`, `onContentTransformed` and `onFormatRendered`, the reply from Node carries every key of the hook's return except `frontMatter`. Front matter is read-only context on these hooks: Alloy never read it from a hook's return, and it hands the next hook in a chain the page's own front matter (issue #1216). The bridge sent it back all the same, and Alloy decoded it for every page.

- **What stays the same.** The hook still gets the page's front matter. Everything else it returns comes back, with keys in order: `html` or `content`, `toc`, `addDependencies`, `url`, `path` and any key the hook adds. A return with only `html` still works. The next hook in a chain still gets the page's front matter. The site's output is the same, byte for byte.
- **Only these three hooks.** On any other hook, a key named `frontMatter` is data like any other and comes back: `onContentLoaded` can change a page's front matter, and a data hook's object can have a key of that name.
- **Why the bridge leaves it out, and Alloy doesn't just skip it.** A page's front matter holds all of the site's global data (the cascade's Global tier). Measured with throwaway code on a generated site with 838 pages, 145 KB of global data and one Node `onPageRendered` hook that returns the page, on 4 cores:

  | | Build |
  |---|---|
  | Before | about 10s |
  | Alloy skips decoding the front matter it is sent | about 2.3s |
  | The bridge doesn't send it | about 1.7s |
  | The same site with no plugin | about 0.09s |

  Before, 54% of the build's CPU samples were in `ordered.UnmarshalJSONValue` reading replies, and most of the rest was garbage collection for it. The output was identical in all three builds.

  That hook does no work of its own. With a hook that server-renders Web Awesome components through Lit SSR, as the SSR docs describe, on the same 838 pages and global data:

  | | Build |
  |---|---|
  | Before | about 18s |
  | Alloy skips decoding the front matter it is sent | about 10.4s |
  | The bridge doesn't send it | about 8.4s |
  | The same site with no global data | about 6.3s |

  So about 6.3s is the rendering itself, in Node, and the rest is global data crossing the bridge. The output was identical again. With the fix as merged (#1511), that site builds in about 7.4s, with the same output. #1508 reports 29.5s for a build of an 838-page site on v0.11.0, up from 17.3s on v0.8.0.
- **What this doesn't cover.** Alloy still sends the front matter to the hook for every page: nearly all of the 1.7s that remain on the first site, and about 1s of the 7.4s the SSR site takes with the fix as merged. #1508 lists ways to cut that. `.wasm` plugins aren't covered. A JS plugin without Node never made this round trip: with the same hook, the hook stage took about 0.7s on that site.

Tests: `internal/plugin/node_hook_reply_test.go`. The reply-size specs read the bytes the bridge receives through `CountReplyBytes`, a test-only seam in `internal/plugin/export_test.go`.

### Lifecycle Events (all tiers)

Hooks receive JSON-serializable payloads so they work across all plugin tiers (Go built-in, QuickJS, WASM, Node). Go struct pointers are not visible to JS or WASM — the pipeline must serialize before calling and deserialize the return value.

#### Per-page hooks (page object)

These fire **once per page** (or once per format body for `onFormatRendered`). All three per-page hooks follow the same read-only context convention: `frontMatter`, `url`, and `path` are present in the payload for conditional logic but are NOT applied back from the return value. `onContentTransformed` applies back `html`, `toc`, and `addDependencies` only (issue #1201). `onPageRendered` applies back `html` and `addDependencies` only. `onFormatRendered` applies back `content` and `addDependencies` only. The payload contains only page data — no `site`, `collections`, or `taxonomies`. Site-level mutations belong in `onConfig` or `onAfterValidation`. **`onPageRendered` fires only for pages with HTML output** — pages whose `Outputs` does not include `"html"` are excluded (issue #1102). `onFormatRendered` fires once per non-HTML format body with the format string in the payload (issue #1102).

| Event | Payload | Returns | When |
|---|---|---|---|
| `onContentTransformed` | `{ html, toc, path, url, frontMatter }` | `{ html, toc }` (only `html` and `toc` applied back) + optional `addDependencies` | After Markdown→HTML, before layout. Plugin modifies rendered content and TOC. `frontMatter`, `url`, `path` are read-only context (issue #1201). |
| `onPageRendered` | `{ html, frontMatter, url, path }` | `{ html }` (only `html` applied back) + optional `addDependencies` | After template rendering, **HTML output only** (issue #1102). Plugin post-processes final HTML with front matter context for conditional transforms. Pages with only non-HTML outputs (e.g., `outputs: ["json"]`) are excluded — use `onFormatRendered` for those. |
| `onFormatRendered` | `{ format, content, url, path, frontMatter }` | `{ content }` (only `content` applied back) | After format rendering (issue #1102). Fires once per non-HTML format body. `format` is the output format string (e.g., `"json"`, `"xml"`). For pages with only non-HTML outputs, fires for the primary rendered body. Does not fire for HTML-only pages. |

**`addDependencies` — plugin dependency tracking (issue #1100).** Both per-page hooks accept an optional `addDependencies` array in the return value. When present, the pipeline tracks a reverse index mapping each dependency path to the pages that depend on it. This enables targeted incremental rebuilds when external files change — only pages whose dependencies changed are re-rendered, not the entire site. See §2 (Plugin Dependency Tracking — Targeted Incremental Rebuilds) for the full rebuild flow.

The `addDependencies` array contains project-relative file paths (forward-slash normalized). Non-array values are ignored with a warning. Non-string entries within the array are filtered out with a warning. An empty array is valid (no dependencies for this page from this hook). Dependencies are re-tracked on each build from the current hook output — stale entries from previous builds do not persist.

```javascript
// Example: add lazy loading + build TOC for non-markdown pages
alloy.hook("onContentTransformed", {}, (page) => {
  page.html = page.html.replace(/<img /g, '<img loading="lazy" ');
  
  // Build TOC from HTML for pages that didn't go through goldmark
  if (!page.toc || page.toc.length === 0) {
    page.toc = extractHeadingsFromHTML(page.html);
  }
  
  return page;
});

// Example: minify final HTML (post-processing with front matter context)
// onPageRendered receives a page object — pages/pageFields do not apply
alloy.hook("onPageRendered", {}, (page) => {
  page.html = page.html.replace(/\s+/g, ' ').trim();
  return page;
});

// Example: conditional transform based on front matter (issue #1095)
alloy.hook("onPageRendered", {}, (page) => {
  if (page.frontMatter.layout === "demo") return page; // skip demo pages
  page.html = page.html.replace(/<h2/g, '<h2 class="styled"');
  return page;
});

// Example: SSR plugin declaring component dependencies (issue #1100)
alloy.hook("onPageRendered", {}, (page) => {
  const { html, components } = renderSSR(page.html);
  return {
    html,
    addDependencies: components.map(c => `elements/${c}/${c}.js`)
  };
});

// Example: i18n plugin declaring translation file dependencies (issue #1100)
alloy.hook("onContentTransformed", {}, (page) => {
  const translated = applyTranslations(page.html, page.frontMatter.lang);
  return {
    ...page,
    html: translated,
    addDependencies: ['locales/en.json', 'locales/shared.json']
  };
});

// Example: post-process JSON output format (issue #1102)
alloy.hook("onFormatRendered", {}, (payload) => {
  if (payload.format === "json") {
    // Minify JSON output
    payload.content = JSON.stringify(JSON.parse(payload.content));
  }
  return payload;
});

// Example: conditional format processing based on front matter (issue #1102)
alloy.hook("onFormatRendered", {}, (payload) => {
  if (payload.frontMatter.skipFormatTransforms) return payload;
  if (payload.format === "xml") {
    payload.content = payload.content.replace(/<title>/g, '<title xmlns:dc="...">');
  }
  return payload;
});
```

**`onPageRendered` HTML-only restriction (issue #1102):** `onPageRendered` fires only for pages whose `Outputs` includes `"html"`. Determination: if `page.Outputs` is nil or empty, the page defaults to `["html"]` and `onPageRendered` fires. If `page.Outputs` contains `"html"` (e.g., `["html", "json"]`), `onPageRendered` fires for the HTML body. If `page.Outputs` does not contain `"html"` (e.g., `["json"]`), `onPageRendered` does not fire — the page's rendered body routes through `onFormatRendered` instead. This matches the hook's name and every existing plugin's assumption that the payload is HTML.

**`onFormatRendered` payload contract (issue #1102):** The payload is a typed struct with five fields: `format` (output format string, e.g., `"json"`, `"xml"`), `content` (rendered format body as string), `url` (page URL), `path` (page relative path), `frontMatter` (page front matter as plain object). Only `content` in the return is applied back to the format body — `format`, `url`, `path`, and `frontMatter` are read-only context for conditional processing. Malformed returns are ignored and the previous content is kept. This event is outside the hook-return rule of issue #1179, because its payload is rebuilt before every hook (see "A hook's return must carry the field it exists to produce"):

- **`nil`/`undefined` return** — no-op, original content preserved.
- **Map without `content` key** — original content preserved.
- **Non-string `content` value** — original content preserved.

**`onPageRendered` return value edge cases (issue #1120) — superseded by issue #1179.** #1120 handled four malformed returns gracefully: `nil`/`undefined`, a map without `html`, a non-string `html`, and a bare-string return. That only ever covered the last hook in a chain. All four are now errors raised at the hook that returned them — see "A hook's return must carry the field it exists to produce (issue #1179)".

**`*ordered.Map` front matter conversion:** `buildPageRenderedPayload` calls `convertOrderedMaps()` on `page.FrontMatter` before serialization. Deeply nested YAML maps stored as `*ordered.Map` in Go are recursively flattened to `map[string]interface{}` so plugins receive plain JavaScript objects at all nesting levels.

**`BuildIncremental` parity:** `BuildIncremental` must produce the same `onPageRendered` payload shape as `Build()` — all four fields (`html`, `frontMatter`, `url`, `path`) populated at the field level with correct values, including updated front matter when content changes between incremental rebuilds. `onFormatRendered` must also fire during `BuildIncremental` for pages with non-HTML outputs — the dispatch logic, payload shape, and apply-back behavior must be identical to `Build()`.

#### Per-asset hook (path + content object)

Fires **once per asset file** during asset copy. Payload is a JSON object with `path` (relative within the assets directory, e.g. `css/main.css`) and `content` (file content as a string). Return value's `content` key replaces the asset content written to the output directory. The hook does not fire when the assets directory does not exist or contains no files. If the return value is `null`/`undefined` or has no `content` key, the original content is preserved. The `path` key in the return value is ignored — only `content` is applied back.

| Event | Payload | Returns | When |
|---|---|---|---|
| `onAssetProcess` | `{ path: string, content: string }` | `{ content: string }` | During asset copy. Plugin transforms asset content. |

```javascript
// Example: CSS minification
alloy.hook("onAssetProcess", {}, (asset) => {
  if (asset.path.endsWith('.css')) {
    return { content: minifyCSS(asset.content) };
  }
  return asset;
});
```

#### Pre-taxonomy hook (JSON objects)

Fires **once per language batch** after data cascade but before taxonomy collection. This is the injection point for data-driven pages that need taxonomy participation — Alloy's equivalent of Hugo's content adapters.

| Event | Payload | Returns | When |
|---|---|---|---|
| `onPagesReady` | `{ pages: [{ path, url, frontMatter: { ... }, content: "..." }, ...], siteData: { ... } }` — `pages` is `null` when all hooks use `pages: false` | `{ pages: [...] }` (full array; entries past the existing pages are added, and changes to existing pages are ignored, issue #1430) or `{ addPages: [...] }` (injection only, issue #971). Mutually exclusive — returning both is an error. | After data cascade, before taxonomy collection. Plugin injects virtual pages with front matter (including taxonomy terms). Per-batch firing avoids #521. |

```javascript
// plugins/data-pages.js — Generate per-element demo pages from data
export default function(alloy) {
  alloy.hook('onPagesReady', { data: ["elements"], pages: false }, function(payload) {
    var elements = payload.siteData.elements || [];
    var newPages = [];
    for (var i = 0; i < elements.length; i++) {
      var el = elements[i];
      newPages.push({
        path: 'demos/' + el.slug + '.md',
        url: '/demos/' + el.slug + '/',
        frontMatter: {
          title: el.name + ' Demo',
          layout: 'demo',
          tags: [el.tagName + '-tabs']
        },
        content: '## ' + el.name + '\n\n' + el.description
      });
    }
    return { addPages: newPages };
  });
}
```

**Distinction from `onContentLoaded`**: `onPagesReady` fires before taxonomy collection and content rendering — injected pages get taxonomy terms indexed and raw `content` rendered through the markdown pipeline. `onContentLoaded` fires after content rendering and is limited to **modifying existing pages** (`frontMatter` and `html` are mutable; `content`, `path`, `url` are present for inspection but mutations are not applied back). It cannot inject virtual pages — the return array must be the same length as the input and preserve the original order (indexed by position). If extra pages are appended, the pipeline produces a validation error. Use `onPagesReady` for all virtual page injection; use `onContentLoaded` for post-render front matter enrichment and HTML post-processing.

This also resolves #521 (virtual pages appended to wrong language batch): since `onContentLoaded` no longer supports virtual page injection, the batch routing problem is eliminated. `onPagesReady` fires per language batch inside `applyBatchContext()`, so injected pages are always in the correct batch.

#### Content hooks (JSON objects)

| Event | Payload | Returns | When |
|---|---|---|---|
| `onContentLoaded` | `[{ path, url, frontMatter: { ... }, content: "...", html: "..." }, ...]` | Same shape, same length (modify `frontMatter` and `html` on existing pages) | After content rendering. Fires once with full pages array. Plugin modifies `frontMatter` and `html` on existing pages — `content`, `path`, `url` are present for inspection but mutations are not applied back. Return array must equal input length. Each entry is applied to the page with its `path` and `url`, whatever its position (issue #1391). Extra pages produce a validation error — use `onPagesReady` for injection (#525). |
| `onDataCascadeReady` | `[{ path, url, data: { ... } }, ...]` | Same shape, same length | After cascade resolved. Fires once with full pages array (each entry has per-page cascade data). Plugin enriches cascade data. Each entry is applied to the page with its `path` and `url` (issue #1391); `url` is for matching, and changing it is not applied back. |

**Hook results are matched to pages by path and URL (issue #1391).** `onContentLoaded` and `onDataCascadeReady` get a list of pages and give back a list of the same length. Alloy applies each returned entry to the page it came from, found by its `path` and `url` together, in a full build and in an `alloy dev` rebuild alike:

- **Every page gets its own result.** A paginated source file makes several pages with one `path` and different URLs (`/list/`, `/list/page/2/`, …). Each of them gets what the hook returned for it. Before, results were matched by `path` alone, so every result for a paginated source landed on its last page and the others got nothing.
- **Order doesn't matter.** A hook may return its entries in any order.
- **`onDataCascadeReady` gets `url` too.** Each entry has `path`, `url` and `data`. As with `onContentLoaded`, `path` and `url` are for matching: changing them is not applied back.
- **A scoped hook changes only the pages in its scope.** A hook whose `pages` glob selects `/list/` changes that page and no other page made from the same file.
- **Every page sent to the hook gets exactly one entry.** An entry with no `url`, or a `url` no page sent to the hook has, is matched by `path` alone when only one page sent to the hook has that path. An entry whose `url` is another sent page's, not the page with its `path`, is not matched by `path`: its `path` and `url` disagree, so it can't be placed. The build fails with an error that names the hook and the path when Alloy can't place an entry on exactly one page that has no entry yet: when several pages sent share its path, when no page sent has its path, or when its page already got another entry. An entry that isn't an object, such as `null`, fails it the same way (issue #1399), naming the hook: it leaves some page with no entry. Nothing is guessed. An `alloy dev` rebuild reports it the way it reports any hook error, as a warning, and applies none of that hook's changes for that rebuild. A hook that builds its entries from the ones it got, such as `pages.map(p => ({ ...p, data: { ...p.data, badge: "x" } }))`, keeps `path` and `url` and needs no change.

#### Per-build hooks (JSON objects)

Fire **once per build**. Payload is a JSON-serializable representation of the Go type. The pipeline converts Go structs to `map[string]interface{}` before calling, and applies returned changes back.

| Event | Payload | Returns | When |
|---|---|---|---|
| `onConfig` | `{ title, baseURL, build: { output, clean }, structure: { ... }, passthrough: [...], plugins: { workers, timeout }, ... }` | Same shape (mutable allowlist applied — see below) | After config loaded, before validation. Plugin mutates config fields in the mutable allowlist. |
| `onBeforeValidation` | `{ outputPaths: ["about/index.html", "blog/index.html", ...] }` | `{ addOutputs: { "path": "source" } }` | Before conflict detection. Plugin adds output paths via `addOutputs` map. Added paths feed into `DetectConflicts()`. Return without `addOutputs` is no-op. Unrecognized keys produce error even alongside `addOutputs`. |
| `onAfterValidation` | `{ outputPaths: [...], cascade: { ... } }` | `{ cascade: { ... } }` | After validation passes. Plugin inspects output manifest and injects cascade data. `outputPaths` is read-only (changes ignored). `cascade` changes merged into `siteData`. Return without `cascade` is no-op. Unrecognized keys produce error even alongside `cascade`. |
| `onDataFetched` | `{ <sourceName>: <data>, ... }` | Same shape | After external data fetched. Plugin modifies fetched data. |

**onConfig mutation semantics (issue #973)** — `onConfig` fires after config loading and defaults but before validation, output-dir resolution, and worker-pool spawn. The plugin receives the full config as a JSON object and returns a modified copy. The pipeline applies returned changes back to `cfg` for a **mutable allowlist** only:

| Mutable field | JSON path | Notes |
|---|---|---|
| Output directory | `build.output` | Redirects where the pipeline writes files |
| Clean before build | `build.clean` | Controls output directory cleanup |
| Content directory | `structure.content` | Redirects where content files are discovered |
| Layouts directory | `structure.layouts` | Redirects where layout files are resolved |
| Assets directory | `structure.assets` | Redirects where asset files are processed |
| Static directory | `structure.static` | Redirects where static files are copied from |
| Data directory | `structure.data` | Redirects where data files are loaded from |
| Passthrough mappings | `passthrough` | Modifies external-path-to-output-path mappings |
| Worker pool size | `plugins.workers` | Controls hook worker pool size (before spawn) |
| Hook timeout | `plugins.timeout` | Controls timeout for subsequent hook calls |

**Not mutable via onConfig:** `title`, `baseURL`, `language`, `content`, `data`, `taxonomies`, `pagination`, `sitemap`, `collections`, `watch`, `sources`, `ssr`, `languages`, `structure.plugins` (plugins are already loaded before `onConfig` fires — changing the directory has no effect), `structure.components` (component directory is used by the watcher and incremental builder which are configured before `onConfig` fires). Changes to non-mutable fields are ignored; the pipeline preserves the original values for those fields. Internal fields (`projectRoot`, `verbose`, `quiet`, `refetch`, `includeDrafts`) have `json:"-"` tags and are never visible to plugins.

**Return type enforcement:** `onConfig` must return a JSON object (same shape as the input). Returning a non-object (string, number, array, null) produces a build error identifying `onConfig` as the source. This prevents silent data loss from plugins that forget to return the config.

**Multiple hooks chain correctly:** When multiple plugins (or the same plugin) register multiple `onConfig` hooks, they execute in priority order. Each hook receives the return value of the previous hook (not the original config). The pipeline applies the final chained result to `cfg` via the mutable allowlist. This allows composable config transformations across plugins.

**Every build starts from the site's own config (issue #1640).** `onConfig` gets the config as loaded, with the command's options (such as `--base-url` and `--output`), on every build: at startup and on each full rebuild in `alloy serve` and `alloy dev`. It never gets what the hooks made of it in an earlier build, and that also goes when the plugin that made a change is edited or deleted. An incremental rebuild in `alloy dev` doesn't fire `onConfig`, and uses the config of the last full build. Before #1640, each full rebuild started from the changed config, so a hook that adds a passthrough added it twice: the rebuild failed with an output path conflict, and `alloy serve` stopped at the first edit. A `patch` changeset.

**Edge cases (issue #999):**
- **Null/nil return**: Returning null from an `onConfig` hook produces a build error identifying `onConfig` as the source. Plugins must return the config object.
- **Hook timeout**: When an `onConfig` hook exceeds the configured timeout, `RunWithTimeout` restores the payload that was passed to that hook (`preHook`). The timed-out hook's mutations are discarded while earlier successful hooks' mutations are preserved. For a single-hook chain, this restores the original `*config.Config`; `applyOnConfigResult` treats `*config.Config` as a no-op.
- **Timeout value constraints**: `plugins.timeout` values ≤ 0 are ignored — only positive values update `cfg.Plugins.Timeout`. This prevents a plugin from accidentally causing immediate timeout enforcement on subsequent hooks.
- **Passthrough empty `from`**: Passthrough entries with empty `from` are silently skipped during `applyOnConfigResult` — they are filtered out of the applied `cfg.Passthrough` slice. The JS hook chain sees all entries (filtering is Go-side only).

**Path-containment validation (issue #998)** — All directory path fields in the mutable allowlist (`build.output`, `structure.content`, `structure.layouts`, `structure.assets`, `structure.static`, `structure.data`) are validated against path traversal before being written to `cfg`. Validation rejects:
- **Absolute paths** (e.g., `/tmp/evil`, `/etc`) — `resolveDir` returns absolute paths as-is, bypassing project-root sandboxing entirely. With `clean: true` (default), `CleanOutputDir` would run `os.RemoveAll` on arbitrary filesystem locations.
- **Relative paths that traverse above the project root** (e.g., `../../etc`, `..`) — after `filepath.Clean`, any path starting with `..` escapes the project root. `resolveDir` would resolve these to directories outside the project tree.
- **Current directory `.` and empty string `""`** — `filepath.Clean("")` returns `"."`, which resolves to the project root itself. With `clean: true` (default), `CleanOutputDir` would run `os.RemoveAll` on every entry in the project root — deleting content, layouts, plugins, and all source files. Neither `validateOutputDir` nor the absolute/traversal checks catch this case; it must be explicitly rejected.

Validation normalizes paths via `filepath.Clean` before the traversal check and before storing the value in `cfg`. This means `subdir/../dist` is accepted (cleans to `dist`, which is a valid relative path) while `../../etc` is rejected (cleans to `../../etc`, which starts with `..`). Paths that fail validation produce a build error identifying the field name (e.g., `"build.output"`, `"structure.content"`) and the type of violation (absolute path or path traversal). The validation runs inside `applyOnConfigResult` before writing each string field to `cfg` — this ensures no downstream code (`resolveDir`, `validateOutputDir`, `CleanOutputDir`, `CopyPassthrough`) ever sees an unsafe path. Non-path fields (`build.clean`, `plugins.workers`, `plugins.timeout`) are not subject to path validation.

**Passthrough path validation (issues #1031, #1034)** — Passthrough `from` and `to` fields set via `onConfig` are filesystem paths and receive the same path-containment validation as `build.output` and `structure.*` fields. Config-file passthrough intentionally supports absolute `from` paths and `../relative` for cross-project asset sharing (§1h), but plugin-sourced passthrough is untrusted — a plugin could set `from: "/etc/shadow"` to exfiltrate sensitive files into the output directory, or `to: "../../evil"` to write files outside the output directory.

**Write containment (issue #1254).** The rule splits on *direction*, not on where the value came from: **a path Alloy reads from may leave the project; a path Alloy writes to may not.** Config-file values were never checked, so `passthrough[N].to` and `build.output` could both place files outside the project entirely while the build reported success.

| Field | Direction | Bound |
| --- | --- | --- |
| `passthrough[N].from` | reads | May leave the project — absolute and `../relative` stay supported for cross-project asset sharing (§1h) |
| `passthrough[N].to` | writes | Must resolve inside the output directory |
| `build.output` | writes | Must resolve inside the project root |
| A page's URL and `aliases` | writes | Must resolve inside the output directory (§1b, issue #1773) |
| `structure.*` | reads | Unchanged |

**An absolute `build.output` (issue #1784).** An absolute path inside the project means the same as the relative one: `alloy build` writes there, `alloy dev` and `alloy serve` serve the pages from there and copy changed files there. Before #1784, the two servers put the project's path in front of it a second time, so every page was a 404. A `patch` changeset.

**The write half of this rule is source-independent; the read half is not.** A path Alloy writes to is bounded whether the value came from a config file or a plugin — the plugin path already enforced that via `validateOnConfigPath`, and the config-file path now enforces the same thing, so the two stop disagreeing about which writes are legal.

Reads are the opposite, and the distinction is trust, not direction alone. A config file is authored by the person running the build, so `from` pointing outside the project is a deliberate choice about their own machine. A plugin is untrusted code: PLAN.md's existing rule that plugin-sourced `from` rejects absolute paths and traversal **stays exactly as it is**, because a plugin setting `from: "/etc/shadow"` would copy that file into the published output. Nothing in this section relaxes the plugin-side `from` check.

| | Config file | Plugin (`onConfig`) |
| --- | --- | --- |
| `from` (reads) | May leave the project (§1h) | Must stay inside — unchanged |
| `to` (writes) | Must stay inside the output directory | Must stay inside — unchanged |
| `build.output` (writes) | Must stay inside the project root | Must stay inside — unchanged |

**The bound is computed, not assumed.** `cfg.ProjectRoot` is the directory containing the config file, or `--root` when given. `resolveDir` joins any relative value onto it and returns absolute values unchanged. A value is contained if, after `filepath.Join` and `filepath.Clean`, the result is still under its bound — resolving the path first is what catches `../..` climbing, since the escape only becomes visible after the join collapses.

**Rejected shapes**, each a build error at config validation, before anything is written:
- `..` climbing above the bound — `to: "../../STOLEN"`, `output: "../../ESCAPED"`.
- An absolute write path. `build.output: "/var/www"` is rejected outright. An absolute `passthrough[N].to` is rejected rather than silently reinterpreted: today it is joined onto the output directory, so `to: "/srv/assets"` quietly produces `_site/srv/assets/…` — a path the author never asked for.
- A `to` resolving to the output directory root itself is allowed (`to: "."` means "copy into `_site`"). A `build.output` resolving to the project root is not — and this is the most destructive case in this section, not a tidiness rule. Verified against the built CLI: `build.output: "."` makes the project its own output directory, and because `build.clean` defaults to true the clean **deletes the entire source project** — content, layouts, and the config file itself — leaving only the rendered output behind, with exit 0. Any value that normalizes to the root is rejected, including `.` and `subdir/..`.

**Errors name the field and the offending value**, matching the plugin path's existing shape so config-sourced and plugin-sourced failures read alike:

```text
validation error: passthrough[0].to: path "../../STOLEN" writes outside the output directory
validation error: build.output: path "../../ESCAPED" writes outside the project root
```

**A passthrough entry can't copy the site into itself (issue #1690).** Two entries fail at config validation, before anything is written:
- **No `from`,** or an empty one, such as an entry with a typo in the key.
- **A `from` folder that contains the output directory,** such as `"."` or `".."`. It's fine when `exclude` leaves the output directory out, since the copy never enters it.

```text
validation error: passthrough[1].from: missing
validation error: passthrough[0].from: "." contains the output directory
```

Before #1690, the copy went on copying its own output until the path was too long, and left hundreds of nested folders in `_site`. A `patch` changeset: such a build always failed.

**Migration.** A site whose config writes outside the project builds today and will start failing. That is intended: such a build is placing files somewhere the author is unlikely to have meant, and the files it writes there cannot participate in output path conflict detection (§Pre-Build Validation), because nothing else claims paths outside the output directory. Closing this is what lets the claim set be treated as covering every file a build writes.


Validation rules for `passthrough[N].from`:
- Reject absolute paths (e.g., `/etc/shadow`)
- Reject `..` traversal above project root (e.g., `../../etc`, `..`, `a/../../etc`)
- Reject `.` (project root — would copy the entire project including `_site` into output)
- Accept safe relative paths (e.g., `vendor/assets`)
- Accept paths with embedded `..` that resolve within the project root (e.g., `subdir/../vendor` → `vendor`)

Note: entries with empty `from` values are silently skipped by the existing passthrough deserialization filter *before* validation runs. This means `from: ""` is never validated (never reaches `validateOnConfigPath`), so `filepath.Clean("")` → `"."` rejection does not apply. This is safe — no files are copied for an entry with no source path.

Validation rules for `passthrough[N].to`:
- Reject absolute paths (e.g., `/var/www/public`)
- Reject `..` traversal (e.g., `../../evil`, `..`)
- Accept any value whose `filepath.Clean` result is `"."` — this includes `"."`, `"./"`, `"subdir/.."`, and similar equivalent forms. All mean "root of the output directory", which is a valid destination. This differs from `build.output` where `"."` is dangerous (targets the project root for `CleanOutputDir` deletion). The implementation must clean the value first, then compare — not compare the raw value.
- Accept empty string `""` — means "root of the output directory" (default behavior). Empty `to` bypasses validation entirely.
- Accept safe relative paths (e.g., `assets/vendor`)
- Accept paths with embedded `..` that resolve safely (e.g., `subdir/../assets` → `assets`)

Error messages must include the zero-based array index (e.g., `passthrough[2].from`) so plugin authors can identify which mapping entry failed. Passthrough path validation runs alongside the existing `build.output`/`structure.*` validation — all validations must pass before any values are written to `cfg`, preventing partial config mutation on failure.

```javascript
// Example: redirect output directory via onConfig
alloy.hook("onConfig", {}, (config) => {
  config.build.output = "dist";
  return config;
});
```

**Data mutation via hooks** — To modify site data that templates see, use per-build hooks. The hook receives the data object, modifies it, and returns it. The pipeline applies the returned value. This is the only way to add or change data that flows into templates — `alloy.data` in filters/shortcodes is read-only.

**What `.size` and `.first` give after a data hook (issue #1396).** `onDataFetched` and `onAfterValidation` write what they return back into `site.data`. After either hook, each top-level entry of `site.data` reads `size` and `first` by where it came from, at every depth inside it:

- **A data file** (from the data directory or `data.files`): `{{ x.size }}` is the key count and `{{ x.first }}` the first key and value, as without a hook (issue #1363). This holds even when the hook changed the entry or replaced it.
- **Every other entry** lets its own keys win: if it has a `size` or `first` key, `{{ x.size }}` and `{{ x.first }}` give those values. That covers a plugin source, a REST or GraphQL source, and a key a hook adds. It's what a source gives without a hook (issue #1392).

Details:

- An entry is judged by its top-level key, not by where its value came from. An object a hook copies from a data file into a new key lets its own keys win.
- A source whose `as` is the same key as a data file replaces that file's data, and counts as a source.
- A key that `onDataFetched` adds counts as a hook's key in `onAfterValidation` too.
- The rule is the same on QuickJS and Node. It holds in an `alloy dev` rebuild that runs `onDataFetched` again after a data file edit.
- Without a hook, nothing changes.

Before #1396, `onDataFetched` made every entry read like a data file, so a source's own `size` gave its key count. `onAfterValidation` did the reverse: every entry, data files included, let its own keys win. Key order after `onAfterValidation` is #1401. Sources missing from `site.data` after an `alloy dev` data edit is #1402.

Tests: `internal/pipeline/data_hook_own_keys_test.go`, and "DataFileValue" in `internal/ordered/map_test.go`, which checks that a data file's object loses an own-keys mark at every depth (issue #1406). No build can mark one today, so only a unit test can reach that case.

**Virtual page injection (issues #518, #525, #971)** — `onPagesReady` is the only hook that supports virtual page injection. Two return shapes are supported: `{ pages: [...] }` appends virtual pages at indices `>= originalCount` of the returned array (changes to existing pages are ignored, issue #1430); `{ addPages: [...] }` appends all entries as virtual pages without touching existing pages (injection-only, issue #971). Required fields on each virtual page: `path` (source-relative identifier, e.g. `demos/button.md` — used as `RelPath` and `RenderedContent` key) and `url` (permalink, e.g. `/demos/button/` — used for output path computation). Optional: `frontMatter` (including `layout` and taxonomy terms like `tags`), `content` (raw markdown — rendered through the content pipeline). Virtual pages flow through the full remaining pipeline: taxonomy collection, content rendering, layout resolution, template rendering, and output writing. `layout: false` skips layout wrapping. Output-path collisions between a virtual page and a real page produce a build error (e.g., `/demos/button/` and an existing page that writes to the same output file). Missing `path`/`url` produces a validation error. Virtual pages are included in `PageCount`. `onContentLoaded` cannot inject virtual pages — it is limited to modifying `frontMatter` and `html` on existing pages.

**File-derived virtual page dependency tracking (issue #1058)** — Virtual pages injected by `onPagesReady` support an optional `dependencies` field — an array of project-root-relative file paths that the virtual page was built from. This enables selective incremental rebuilds: instead of re-rendering all virtual pages on every incremental rebuild (#970 naive approach), only virtual pages whose source files changed are re-rendered.

```javascript
// Plugin example: element demo wrapper pages
virtualPages.push({
  path: '_virtual/elements/accordion/demo/accents.html',
  url: '/elements/accordion/demo/accents/',
  dependencies: ['elements/rh-accordion/demo/accents.html'],
  frontMatter: { layout: 'demo-wrapper' },
  content: demoBodyHTML,
});
```

Dependency semantics:

| `dependencies` value | Incremental rebuild behavior |
|---|---|
| absent (field not present) | Safe fallback — virtual page is always re-rendered (same as pre-#1058 behavior) |
| `[]` (empty array) | Tracked — the page has explicitly declared it depends on no local files; skipped during file-change-triggered incremental rebuilds |
| `['elements/button/demo.html']` | Tracked — re-rendered only when `elements/button/demo.html` appears in `changedFiles` |
| `['a.html', 'b.html', 'c.html']` | Tracked — re-rendered when ANY dependency appears in `changedFiles` |
| `"not-an-array"` or `42` (non-array) | **Build error** — `dependencies must be an array, got <type>` |
| `[42, true]` (non-string entries) | **Build error** — `dependencies[N] must be a string, got <type>` |
| `["/absolute/path"]` | **Build error** — `dependencies[N]: absolute paths not allowed` |
| `["../../etc/passwd"]` | **Build error** — `dependencies[N]: path escapes project root` |

The distinction between absent `dependencies` and `dependencies: []` is intentional: absent means "I don't know what I depend on" (conservative — always re-render), while empty means "I depend on nothing file-specific" (e.g., the page is derived from fetched data via `alloy.source()`).

All dependency paths must be project-root-relative with forward slashes (e.g., `elements/button/demo.html`). The pipeline normalizes `changedFiles` to the same format via `filepath.ToSlash()` before comparison.

On initial build (`previousCache` is nil), all virtual pages are rendered regardless of dependencies — dependency filtering only applies to subsequent incremental rebuilds.

**Cache persistence**: The build cache stores a reverse dependency map `virtualDependencies: map[string]map[string]bool` (source path → set of virtual page RelPaths). Methods: `TrackVirtualDependency(virtualRelPath, sourcePath)` records a dependency; `InvalidatedVirtualPages(changedFile) []string` returns virtual pages that depend on the given source file (nil if no virtual pages depend on it). The map is populated after `onPagesReady` completes and deep-copied by `Clone()`. This follows the same pattern as the existing `templates` and `directoryData` cache maps.

```javascript
// plugins/enrich-data.js
export default function(alloy) {
    // Add computed data after external sources are fetched
    alloy.on("onDataFetched", { data: ["team"] }, (data) => {
        if (data.team) {
            data.teamCount = data.team.length;
            data.teamByDepartment = {};
            for (const member of data.team) {
                const dept = member.department || "unassigned";
                if (!data.teamByDepartment[dept]) data.teamByDepartment[dept] = [];
                data.teamByDepartment[dept].push(member);
            }
        }
        return data;  // returned value replaces the pipeline's data
    });

    // Inject computed data into the cascade after validation
    alloy.hook("onAfterValidation", {}, (payload) => {
        // payload.outputPaths is read-only — validated output paths
        // payload.cascade is the site data — mutable
        payload.cascade.buildTimestamp = new Date().toISOString();
        payload.cascade.totalOutputs = payload.outputPaths.length;
        return payload;  // cascade changes are merged back into siteData
    });
}
```

Templates can then use `{{ site.data.teamCount }}`, `{{ site.data.teamByDepartment }}`, `{{ site.data.buildTimestamp }}`, and `{{ site.data.totalOutputs }}`.

#### Read-only hooks (return value ignored)

Fire **once per event**. Plugins observe but cannot modify.

| Event | Payload | When |
|---|---|---|
| `onBuildComplete` | `{ pageCount: 42, duration: "127ms", errors: [], outputDir: "_site" }` | After output written. |
| `onDevServerStart` | `{ port: 3000, url: "http://localhost:3000" }` | Dev server ready. |

#### Actionable hooks — `onFileChanged` (issue #1100)

`onFileChanged` fires once per debounced file change batch in watch mode. Unlike read-only hooks, its return value is processed by the dev server to trigger targeted incremental rebuilds and Node bridge restarts.

**Payload:** Array of file change event objects: `[{ path: "elements/rh-icon/rh-icon.js", type: "passthrough" }]`. Each object has `path` (project-relative file path) and `type` (the classified `ChangeType`: `"content"`, `"layout"`, `"data"`, `"asset"`, `"static"`, `"component"`, `"passthrough"`, `"plugin"`).

**Return value:** `{ invalidateByDependency: string[], restart: boolean }` — or nil/undefined for read-only observation (backward compatible).

| Field | Type | Description |
|---|---|---|
| `invalidateByDependency` | `string[]` | Dependency file paths to look up in the reverse index. Pages that declared these as dependencies via `addDependencies` are added to the incremental rebuild set. |
| `restart` | `boolean` | When `true`, the dev server restarts the Node bridge subprocess before running the incremental rebuild. Required when dependency files are JS modules that were `import()`-ed — Node's ESM module cache holds stale references. Not needed when plugins read dependency files via `fs.readFile()`. Default: `false`. |

**Processing:** `ParseFileChangedResult` extracts the structured return value. Non-map returns (nil, string, boolean) are treated as no-op for backward compatibility. Unrecognized keys are ignored (forward compatible). Non-array `invalidateByDependency` produces a warning and is treated as nil. Non-string entries within the array are filtered out with a warning. Non-boolean `restart` values (numeric, string, nil) default to `false` with a warning — JS-truthy values like `1` or `"yes"` are not valid boolean restart values in Go. When a recognized key is present but malformed (e.g., `restart: 1` as the sole key), the result is non-nil with a warning, not nil — returning nil would mean "no recognized keys found" which is incorrect.

```javascript
// SSR plugin: detect component file changes, trigger targeted rebuild
alloy.hook("onFileChanged", {}, (events) => {
  const changed = events
    .filter(ev => ev.path.startsWith("elements/") && ev.path.endsWith(".js"))
    .map(ev => ev.path);

  if (changed.length > 0) {
    return { invalidateByDependency: changed, restart: true };
  }
});

// Sass plugin: detect partial changes, rebuild dependent pages
alloy.hook("onFileChanged", {}, (events) => {
  const partials = events
    .filter(ev => ev.path.startsWith("styles/") && ev.path.includes("_"))
    .map(ev => ev.path);

  if (partials.length > 0) {
    return { invalidateByDependency: partials };
    // restart: false — Sass partials are read from disk, no ESM cache
  }
});
```

### Performance Safeguards

- **Timeout**: Each plugin hook and source call has a configurable timeout (default 5s, `cfg.Plugins.Timeout`). Hook functions receive a `context.Context` as their first parameter carrying the timeout deadline. Hooks should check `ctx.Done()` for cooperative cancellation — a timed-out hook's goroutine will not be forcefully killed, but the context signals that its result will be discarded. Hook timeouts discard that plugin's modifications, log a warning, and let the build continue. A hook that finishes after its time limit has timed out, even when its result and the deadline are both ready by the time the caller checks (issue #1447): what it sends is dropped, the pre-hook payload carries on, and one warning is added. A late error counts the same way: it is dropped with one timeout warning and doesn't fail the build. Late means when the hook returned, not when Alloy read its result: a hook that returned in time keeps its result, and its error still fails the build, however late Alloy gets to it, for example on a busy machine. That holds for every hook call: a single payload, each hook in turn, batch hooks and per-item hooks. Source call timeouts (`CallSource`) have different semantics: a timed-out source returns a fetch error that aborts the build (per §5 — source failures are fatal). A slow source handler (DNS timeout, unresponsive CMS API) must not hang the build indefinitely.
- **Batching**: Pages are sent to Node plugins in batches (not one-at-a-time) to amortize IPC overhead. WASM plugins process in-process so batching is unnecessary for IPC amortization, but QuickJS uses `BatchCallHook` for goroutine-free synchronous dispatch — a simple loop calling `CallHook` internally without per-item goroutine/channel/context overhead (issue #1190). On error, `BatchCallHook` wraps with `fmt.Errorf("item %d: %w", i, err)` to identify which payload (0-based index) failed. The existing `registerRuntime` batch detection (type assertion for `BatchCallHook` method) routes `RunBatchWithProgress` through this single-goroutine path. **Zero-item guard (issue #972)**: When a batch hook is called with 0 items (e.g., all pages were filtered by scope or skipped during incremental rebuild), the hook is skipped entirely — no timeout calculation, no subprocess dispatch, no warning. Without this guard, the effective timeout is `timeout × 0 = 0ms`, which expires instantly and produces a spurious warning.
- **Caching**: Node plugin results are cached by content hash. If content hasn't changed, skip the IPC call.
- **Lazy start**: Node process only spawns if Node plugins exist. WASM plugins load in ~1ms.
- **Process reuse**: In dev mode, Node process stays alive between rebuilds.

---

## 6. Content Processing — Two-Phase Rendering

### The Problem This Solves

In 11ty (and similar SSGs), changing a shared component invalidates every page that uses it, causing a full rebuild + full SSR pass. With 720+ pages and design-system components used everywhere, this makes incremental builds useless. The root cause: SSR is coupled to page rendering, and the dependency graph doesn't distinguish data-flow edges from build-ordering edges.

Alloy solves this with **two-phase rendering** and **deduplicated SSR**.

### Phase 1: Content → HTML (Markdown + Template Engine, Two-Pass Render)

```
Source File → Front Matter Extract → Format Detect → Markdown Parse → Merge into Layout → Template Render → Intermediate HTML
```

1. **Front matter extraction**: Split YAML/TOML header from body (delimited by `---` or `+++`)
2. **Format detection**: By file extension (`.md`, `.html`, `.txt`)
3. **Markdown parsing** (`.md` files only):
   - goldmark (CommonMark + extensions: tables, footnotes, task lists, typographer, auto heading IDs, block-level attributes on headings/code blocks/blockquotes/tables)
   - `html.WithUnsafe()` enabled — raw HTML blocks pass through untouched
   - Template tag extensions — `{{ ... }}` and `{% ... %}` patterns are emitted as custom AST nodes (inline or block) and rendered verbatim regardless of the `unsafe` setting. No special delimiters needed.
   - `.html` → no Markdown processing (already HTML)
   - `.txt` → wrap in `<pre>` or passthrough based on config
4. **Content template rendering**: The content body (Markdown-rendered or raw HTML) is rendered through the template engine with page data + site data context, producing a rendered HTML string. Variables assigned in content are scoped to this pass.
5. **Layout rendering**: The rendered content HTML is injected into the resolved layout as `{{ content }}`. The layout is then rendered with the same page data + site data context. Content and layout have isolated scopes — no variable leakage between them. Error line numbers map cleanly to their source file.

**Markdown-only Goldmark invariant (issue #1249).** No pipeline path may hand an `.html` (or `.txt`) content body to Goldmark. Format detection is what decides, and each non-Markdown format has its own contract: Goldmark runs for `.md` only; `.html` bodies reach the template engine exactly as authored; `.txt` bodies go through `RenderText`, which wraps them in `<pre>` and HTML-escapes them. `RenderText` is a transformation, but not a Markdown one — `&` and `<` are escaped there while headings, emphasis, and typographer substitutions are not applied, so `.txt` and `.html` must be asserted separately rather than under one "passes through untouched" claim. This is a whole-pipeline invariant, not a property of one function, because features specified against it inherit its blast radius: the raw block shortcode `>` modifier (§Shortcodes) is defined as meaningless in `.html` precisely because no Goldmark stage exists there to interpret it. A path that violates the invariant silently gives `.html` files Markdown semantics — entity escaping, typographer substitution, `unsafe` filtering, custom-element block parsing, raw-marker stripping, and Markdown-stage build errors — that the rest of the spec says they do not have.

There is exactly one production Markdown entry point in the pipeline, and it must stay that way:

| Entry point | Contract |
| --- | --- |
| `renderPages` (`internal/pipeline/render.go`) | The only pipeline path that renders content. Routes on extension: `.md` → Goldmark, `.txt` → `RenderText`, everything else → body passthrough. |
| `markdownify` filter (`internal/template/filters.go`) | Deliberately outside the invariant. It is an explicit author-invoked filter over a value, not a content file, and forces `TemplateTags: false`. Its input is a string the author chose to render as Markdown, whatever the containing page's extension. |

**SSR Phase 1 is `renderPages`.** Phase 1 has one implementation. `Build()` and `BuildIncremental()` render through `renderPages` and collect the results into the intermediate-HTML map that `BuildPhase2` consumes; SSR does not get a second, simplified renderer of its own.

**`BuildPhase1` is removed** (issue #1249). It was a test-only reimplementation of Phase 1 in `internal/pipeline/ssr.go` that drifted from `renderPages`: it ran Goldmark on every discovered page regardless of extension — violating this invariant — and never rendered templates or applied layouts, so it did not produce Phase 1 output in the first place. It had no production caller; `Build()` and `BuildIncremental()` both go through `renderPages`. Its two `ssr_test.go` specs exercise the Phase 1 → Phase 2 handoff through the real path instead. Adding the missing content-type switch was rejected as a fix: it would have left a second Phase 1 free to drift again, and the `.html` divergence it produced was the second such drift, not the first.

**Template tags in Markdown** work automatically — no special syntax or delimiters needed:

```markdown
# My Article

Published on {{ page.date | date: "%B %d, %Y" }}.

{% for post in collections.blog %}
- [{{ post.title }}]({{ post.url }})
{% endfor %}

<div class="summary" hidden>
  <p>{{ page.description }}</p>
</div>
```

Two custom goldmark extensions handle template tags in markdown:

**Inline TemplateTags extension** — An inline parser that recognizes `{{ }}` and `{% %}` patterns and emits them as custom `TemplateTagInline` AST nodes (not `ast.RawHTML` — template tags must be preserved regardless of the `unsafe` setting). A custom renderer outputs the tag text verbatim, bypassing goldmark's HTML sanitization. Works for inline shortcodes (`{% youtube "id" %}`) and output tags (`{{ page.title }}`).

**Block TemplateBlocks extension** — A block parser that treats any `{% ... %}` tag occupying a line by itself as a block-level node. A `{{% ... %}}` line is not a block tag (the Go-template form was removed in issue #1285). Each such line becomes an independent single-line block — the parser does not track open/close pairing. Tag pairing (`{% tagname %}` / `{% endtagname %}`) is semantic and resolved by Liquid, not by goldmark. The tags are emitted as custom AST block nodes (not `ast.RawHTML` — template tags must be preserved regardless of the `unsafe` setting). A custom renderer outputs the tag text verbatim, bypassing goldmark's HTML sanitization. Content between paired tags is normal markdown (bold, lists, etc. work). This prevents block shortcodes that produce `<div>`, `<section>`, or other block-level HTML from being invalidly nested inside `<p>` tags.

```markdown
<!-- Each {% %} line is an independent block node — goldmark doesn't pair them -->
{% callout "warning" %}
This has **bold** text.

- List item one
- List item two
{% endcallout %}

<!-- This inline shortcode is fine inside a paragraph -->
Watch this video: {% youtube "abc123" %}
```

The block extension activates when:
1. A line starts with `{% tagname` (with optional arguments)
2. The tag is on its own line (not mixed with other inline content)

When the tag is embedded in a line with other text, the inline TemplateTags extension handles it instead — the tag stays inline and `<p>` wrapping is correct.

**Escaping:** To show literal `{{ }}` or `{% %}` in prose without Liquid processing:
- wrap in `{% raw %}...{% endraw %}`
- goldmark's inline code (backticks) and fenced code blocks protect their contents from the auto-detection extension — goldmark's parsers take precedence.

### Custom Element Block Parsing (issue #784)

Custom elements — any HTML tag containing a hyphen in the tag name (`<alloy-code>`, `<wa-tab-group>`, `<my-widget>`) — are treated as **HTML block type 1** (like `<pre>` and `<script>`). This means:

- Content inside is preserved **verbatim** — no markdown processing, no smart quotes, no `<p>` wrapping
- Blank lines inside the element do **not** terminate the block (unlike type 6/7 HTML blocks for `<div>`, `<nav>`, etc.)
- The block ends only at the matching `</tag-name>` closing tag
- Nested custom elements are handled correctly — an inner `</wa-tab>` does not close an outer `</wa-tab-group>`
- Standard HTML elements without hyphens are **unaffected** — `<div>` retains its default type 6 behavior

This is required for any SSG supporting web components (Lit, Web Awesome, Shoelace, etc.). Without it, a blank line inside `<wa-tab-group>` causes Goldmark to resume markdown processing, wrapping subsequent content in `<p>` tags and applying smart quotes.

Configurable via `content.markdown.goldmark.customElements` (default: `true`). Set to `false` to revert to standard Goldmark behavior where custom elements are treated as inline HTML or type 7 HTML blocks.

The custom element block parser triggers on `<`, detects tags with a hyphen in the tag name (custom elements per the HTML spec), and registers at parser priority 800 — after template tag parsing (priority 50) but before the default HTML block parser (priority 900).

### Markdown Render Hooks

Render hooks override how specific markdown element types are rendered to HTML. Instead of goldmark's default output, a Liquid template controls the HTML for that element type. Templates live in `layouts/_markup/`:

```
layouts/_markup/
├── render-blockquote.liquid     # blockquotes (>)
├── render-codeblock.liquid      # fenced code blocks (```)
├── render-codeblock-mermaid.liquid  # language-specific: mermaid code blocks
├── render-heading.liquid        # headings (#, ##, ###)
├── render-image.liquid          # images (![alt](src))
├── render-link.liquid           # links ([text](url))
└── render-table.liquid          # tables (| ... |)
```

If a render hook template exists, Alloy registers a custom goldmark node renderer that delegates to the template instead of emitting default HTML. If no template exists, default goldmark rendering applies. Render hooks run during Phase 1 (markdown rendering) — before template tag processing and layout rendering. Alloy scans `layouts/_markup/` at startup and registers renderers for any templates found.

**Hook files** — Render hook templates are Liquid `.liquid` files (e.g., `render-codeblock.liquid`). Only `.liquid` files are discovered as hooks; a `render-codeblock.html` is not a hook. Hooks read their context as `{{ markup.language }}`.

**Template context** — Each render hook template receives a `markup` object with element-specific properties:

| Template | `markup.*` properties |
|---|---|
| `render-blockquote` | `inner` (rendered inner HTML), `attributes` |
| `render-codeblock` | `inner` (content-escaped code text — angle brackets and ampersands are entity-encoded so HTML displays as text, not markup; quotes are NOT escaped because codeblock inner is element content, not attribute context — issue #962), `language` (HTML-escaped via `html.EscapeString` — language goes into attributes where quote escaping is correct), `attributes` |
| `render-heading` | `inner` (rendered inner HTML), `level` (1-6), `id` (HTML-escaped — custom `{id="..."}` attribute if present, otherwise auto-generated slug via `slugify`), `text` (HTML-escaped plain text), `attributes` (map of goldmark-parsed attributes from `{.class #id key="value"}` syntax) |
| `render-image` | `src` (HTML-escaped), `alt` (HTML-escaped), `title` (HTML-escaped) |
| `render-link` | `destination` (HTML-escaped), `text` (HTML-escaped plain text), `title` (HTML-escaped), `is_external` (boolean: starts with `http://` or `https://`) |
| `render-table` | `inner` (rendered inner HTML — thead/tbody/tr/td), `attributes` |

Render hooks receive only the `markup` object — `page.*` and `site.*` are not available. Page-aware behavior belongs in layouts or plugin hooks (`onPageRendered`).

**Block-level attributes (issue #892)** — Custom goldmark parser extensions enable `{.class #id key=value}` attribute syntax on block elements beyond headings. Attribute syntax follows Hugo's convention:

- **Headings and fenced code blocks** — attributes on the same line (right side):
  ```markdown
  ## My Section {.intro #overview}

  ```go {.highlight}
  fmt.Println("hello")
  ```
  ```
- **Blockquotes and tables** — trailing attributes on the line below the element:
  ```markdown
  > This is an important note
  {.callout}

  | Name  | Role      |
  | ----- | --------- |
  | Alice | Engineer  |
  {.striped}
  ```

The extensions are registered in `CreateGoldmark` when `parser.WithAttribute()` is enabled (i.e., when `AutoHeadingID` is true). `markup.attributes` is a `map[string]interface{}` — keys are attribute names, values are strings. When no attributes are present, `markup.attributes` is an empty map (not nil). This attribute syntax is not part of the CommonMark or GFM specs — it is an extension-level feature following the Kramdown/Pandoc convention, consistent with Hugo's goldmark attribute support. Image and link attributes are not supported (inline elements cannot have trailing attribute blocks).

**Heading hook edge cases (issue #896):**
- Empty heading text (`## {#custom-id}`): `markup.text` is empty, `markup.inner` is empty, `markup.id` uses the explicit `{#id}` attribute (not the empty slug from `slugifyHeading`).
- Multiple nested inline elements (bold wrapping links, inline code): `markup.inner` renders all inline HTML (`<strong>`, `<a>`, `<code>`), `markup.text` strips them to plain text.
- Non-`[]byte` attribute values from third-party goldmark extensions (e.g. `bool`, `float64`): passed through to `markup.attributes` as-is via the type switch default case.
- HookRenderer errors propagate through the heading hook to `RenderMarkdown` as a non-nil error.

**Language-specific code block hooks** — `render-codeblock-{language}.liquid` overrides rendering for a specific fenced code block language. For example, `render-codeblock-mermaid.liquid` renders mermaid blocks as `<div class="mermaid">` instead of `<pre><code>`. The generic `render-codeblock.liquid` is the fallback when no language-specific template matches. Lookup order: language-specific → generic → default goldmark rendering.

**Example: custom code block rendering**

```liquid
<!-- layouts/_markup/render-codeblock.liquid -->
<rh-code-block language="{{ markup.language }}">
  <script type="text/{{ markup.language }}">{{ markup.inner }}</script>
</rh-code-block>
```

**Example: external link detection**

```liquid
<!-- layouts/_markup/render-link.liquid -->
{% if markup.is_external %}
  <a href="{{ markup.destination }}" target="_blank" rel="noopener">{{ markup.text }} <svg class="external-icon">...</svg></a>
{% else %}
  <a href="{{ markup.destination }}">{{ markup.text }}</a>
{% endif %}
```

**Template tag escaping** — The pipeline's `escapeTemplateTagsInCode` step protects `{{ }}`/`{% %}` inside `<code>` elements from Liquid processing. When a render hook replaces `<pre><code>` with a different structure (e.g., `<rh-code-block><script>`), `escapeTemplateTagsInCode` cannot find `<code>` elements to protect. Instead, codeblock render hooks apply two escaping steps to `markup.inner` before passing it to the hook template: (1) Content-only HTML escaping via `escapeHTMLText` — converts `&`, `<`, `>` to entities so HTML tags in code display as text, not markup (issue #947). Quotes (`"`, `'`) are NOT escaped because codeblock `inner` is element content, not attribute context — escaping them to `&#34;`/`&#39;` breaks downstream consumers (e.g., shiki's `decodeHtmlEntities`) that do not decode quote entities (issue #962). (2) Liquid delimiter escaping via `escapeLiquidDelimiters` — converts `{{ }}` and `{% %}` to HTML entities so the template engine does not execute them. Content-only escaping runs first, then Liquid delimiter escaping. This ensures code content is safe regardless of what HTML structure the hook template produces.

**Codeblock inner escaping contract (issue #962)** — The escaping applied to codeblock `markup.inner` and the decoding performed by downstream consumers (e.g., the shiki plugin's `decodeHtmlEntities`) must stay in sync. The producer (`renderFencedCodeBlock`) encodes exactly these entities: `&amp;`, `&lt;`, `&gt;`, `&#123;`, `&#125;`. The consumer must decode exactly those entities to reconstruct the raw source. Adding new entity encodings to the producer without updating consumers will cause literal entity text to appear in highlighted output. Removing decodings from the consumer without updating the producer will cause incorrect display. Changes to either side must check the other. The `language` field uses full `html.EscapeString` (5 characters) because it lands in an HTML attribute context (`lang="…"`) where quote escaping is correct — this is not part of the inner escaping contract.

**Render hook field escaping (issue #952)** — All render hook context fields that carry raw AST values must be HTML-escaped via `html.EscapeString` before passing to the hook template. This prevents markup injection when hook templates output field values in HTML attribute or text contexts. Fields requiring escaping: codeblock `language`; link `destination`, `text`, `title`; image `src`, `alt`, `title`; heading `text`, `id`. Fields that are already rendered HTML (`inner` in heading, blockquote, and table hooks) must NOT be escaped — they contain valid HTML from goldmark's child renderer. Raw HTML the author wrote inside them follows the site's `unsafe` setting (issue #1524). Fields that are safe by construction (`level` as integer, `is_external` as boolean) do not require escaping. Note: heading `id` is safe when it comes from `slugifyHeading` (strips non-alphanumeric chars), but unsafe when overridden by goldmark's quoted attribute syntax (`{id="..."}`) which preserves raw `&`, `<`, `"` in the value (issue #954). The escaping must be applied unconditionally since both paths feed the same field.

**Render hooks keep the author's HTML in `markup.inner` (issue #1524).** In a heading, blockquote or table render hook, `markup.inner` holds the same HTML the element has without the hook. HTML the author wrote inside the element follows `content.markdown.goldmark.unsafe`, as the rest of the page does:

- `unsafe: true`, the default: the HTML passes through. `## Press <kbd>Ctrl</kbd> now` gives a heading hook `Press <kbd>Ctrl</kbd> now`, and a table cell with `one<br>two` gives a table hook `<td>one<br>two</td>`. That holds for inline HTML and for an HTML block inside a blockquote, on one line or several.
- `unsafe: false`: the HTML is left out, and Goldmark's `<!-- raw HTML omitted -->` stands in its place, with or without a hook.

Before #1524, `markup.inner` escaped the author's HTML whatever the setting said: `escapingRawHTMLRenderer` on the child renderer turned inline HTML (issue #951) and HTML blocks (issue #955) into text. That was meant to stop markup injection through a hook. But a site's author writes both the Markdown and the hook, and the `unsafe` setting is already how a site says whether HTML in Markdown is allowed. The effect was that adding a hook changed how a page's own content rendered: the docs site has a `render-table.liquid` hook, and a `<br>` in a table cell there showed as text (issue #1522).

What stays escaped: the fields that hold plain text for attributes, such as a heading's `markup.text`, a link's `markup.text` and an image's `markup.alt` (issue #952), and a code block's `markup.inner`, which is code to show (issue #947).

Tests: `internal/content/render_hook_raw_html_test.go` and `test/integration/render_hook_raw_html_test.go`.

**Implementation** — Custom goldmark node renderers are registered for each supported element type. At startup, the pipeline scans `layouts/_markup/` for render hook templates. For each found template, a custom renderer is registered that calls the Liquid engine with the node's context instead of emitting default HTML. The template is parsed once at startup and reused for every matching node.

**Cache key**: `hash(source_content + front_matter + layout + data_cascade_snapshot)`

Phase 1 output is **intermediate HTML** — it contains raw Web Component tags (`<ds-button>`, `<ds-card>`, etc.) that haven't been SSR'd yet.

### Phase 2: SSR Transform (opt-in — Web Components → Declarative Shadow DOM)

**This phase only runs if `ssr:` is configured.** Without it, Phase 1 output is the final HTML and Web Components render client-side only. Most sites won't need this — it's specifically for projects using Web Components that want server-side rendered Declarative Shadow DOM.

```
Intermediate HTML → Per-Page SSR Command → Final HTML (with DSD)
                 → Scan for Components → Track page-to-component mapping (for cache)
```

1. **Per-page SSR**: For each page, extract the inner content of `<body>` (not the tag itself) and pipe it to the configured `ssr.command` via stdin. The SSR engine (golit) reads stdin, handles all component discovery, rendering, and DSD injection internally, and writes the transformed body content with Declarative Shadow DOM to stdout. Alloy re-inserts the SSR'd body content into the original document skeleton (`<!DOCTYPE>`, `<html>`, `<head>`, `<body>`).
2. **Component tracking**: Before SSR, scan each page's intermediate HTML for custom element tags (anything with a hyphen in the tag name per the HTML spec). Record which pages use which components in `.alloy/components.json` for cache invalidation.

### SSR Command

Alloy does **not** import any SSR engine as a Go dependency. The SSR engine is an external CLI binary that must be installed separately. The `ssr:` config tells Alloy what command to invoke and how to communicate with it:

```yaml
# alloy.config.yaml — exec mode (default)
ssr:
  command: "golit render --defs ./bundles"

# stream mode — persistent process, NUL-delimited
ssr:
  command: "golit serve --stdio"
  mode: "stream"
```

**`mode`** controls how Alloy communicates with the SSR engine:

- **`exec`** (default, can be omitted) — Alloy spawns a new process per page. Pipes page HTML to stdin, reads transformed HTML from stdout, process exits. Simple, no state between pages.
- **`stream`** — Alloy starts the process once and keeps it alive. For each page, writes HTML + `\0` (NUL byte) to the process's stdin, reads until `\0` on stdout. The process stays warm across all pages, amortizing startup cost. Significantly faster for sites with many pages.

**Per-page rendering** — Regardless of mode, the contract is the same: body inner content goes in via stdin, SSR'd body content comes out via stdout. Alloy extracts the content between `<body>` and `</body>` before piping, and re-inserts the result into the original document skeleton after receiving the response. The SSR engine never sees `<!DOCTYPE>`, `<html>`, `<head>`, or `<body>` tags — only the body's inner HTML containing the custom elements.

```
# exec mode — one process per page (body content only)
echo '<h1>Hello</h1><ds-card title="Hi">content</ds-card>' | golit render --defs ./bundles

# stream mode — persistent process, NUL-delimited (body content only)
# Alloy writes: <h1>Hello</h1><ds-card>...</ds-card>\0
# Alloy reads:  <h1>Hello</h1><ds-card><template shadowrootmode="open">...</template>...</ds-card>\0
# (process stays alive until build completes or dev server stops)
```

This separation ensures:
- The document skeleton (`<head>`, `<script>`, import maps) is preserved by Alloy, not the SSR engine
- The SSR engine only processes what it needs — body HTML with custom elements
- SSR engine authors don't need to worry about preserving document structure

The NUL byte (`\0`) is used as the stream delimiter because valid HTML cannot contain it — per the HTML spec (§13.2.2), NUL characters in HTML input are parse errors replaced with U+FFFD. This makes `\0` an unambiguous, zero-overhead message boundary.

The SSR engine owns all component-level concerns: element discovery, deduplication, shadow root rendering, and DSD insertion. Alloy treats it as a black box — body content goes in, SSR'd body content comes out. The document skeleton is Alloy's responsibility.

If the engine binary is not found:

```
[alloy] ERROR SSR command failed: "golit" not found in PATH.
        Install golit or remove the ssr: block from alloy.config.yaml.
        Build aborted.
```

Everything else — component discovery, ignore lists, import maps, concurrency — is configured by the engine's own config (e.g., `golit.yaml`). Alloy doesn't validate or proxy engine settings — if the command returns an error, Alloy surfaces it and aborts.

### SSR Timeout

Per-page rendering is subject to a timeout. If the SSR engine does not return a result within the timeout, Alloy kills the process and reports the failure.

```yaml
ssr:
  command: "golit serve --stdio"
  mode: "stream"
  timeout: "30s"    # per-page timeout, default 30s
```

**`timeout`** is a duration string (e.g., `"30s"`, `"1m"`, `"500ms"`). Default is `30s`. Applies to both exec and stream modes. In exec mode, the process is killed on timeout. In stream mode, the process is killed and recovery is attempted (see below).

### Stream Error Recovery

In stream mode, the persistent process can fail in several ways: crash (unexpected exit), timeout (no response within `ssr.timeout`), or malformed output (no NUL terminator). Alloy handles all three the same way:

1. **Detect**: The process exited, the read timed out, or the output is malformed.
2. **Restart**: Start a new instance of the same command.
3. **Retry**: Re-send the failed page to the new process.
4. **Limit**: If the same page fails twice, skip it with an error and continue with remaining pages. One bad page should not abort a 500-page build.

```
[alloy] ERROR SSR timeout: "content/blog/huge-post.md" did not complete within 30s.
        Restarting SSR process and retrying...
[alloy] ERROR SSR retry failed for "content/blog/huge-post.md". Skipping page.
        (249 of 250 pages rendered successfully)
```

In exec mode, there is no recovery — each page is an independent process. A timeout or non-zero exit fails that page. The build continues with remaining pages and reports all failures at the end.

### Component Tracking for Cache Invalidation

Before passing each page to the SSR command, Alloy scans the intermediate HTML for custom element tags and records which pages use which components. This enables targeted rebuilds when a component source file changes.

**Tracking map** stored in `.alloy/components.json`:

```json
{
  "pageToComponents": {
    "content/blog/post-1.md": ["ds-card", "ds-button"],
    "content/about.html": ["ds-card"]
  },
  "componentToPages": {
    "ds-card": ["content/blog/post-1.md", "content/about.html"],
    "ds-button": ["content/blog/post-1.md"]
  },
  "definitionHashes": {
    "ds-card": "abc123",
    "ds-button": "def456"
  }
}
```

When a component source file changes (detected by file watcher or definition hash comparison), Alloy rebuilds all pages listed in `componentToPages` for that component. Pages not using the changed component are skipped entirely.

### Why This Matters for Incremental Builds

| What changed | Phase 1 | Phase 2 | Pages rebuilt |
|---|---|---|---|
| A blog post's content | Re-render that post | Re-SSR that page | 1 |
| A Liquid layout | Re-render pages using that layout | Re-SSR affected pages | N (layout users) |
| `<ds-button>` component def | Skip entirely | Re-SSR all pages using `<ds-button>` (via component tracking) | 0 re-rendered, M re-SSR'd |
| Global data file | Re-render the pages paginated over `site.data`, or whose `addDependencies` name the file (decided in #1288) | Re-SSR those pages | N (those pages) |

### Markdown Library: goldmark

- Pure Go, fast, CommonMark compliant
- Extensible (custom renderers, AST transforms)
- Used by Hugo — proven at scale
- **Single shared instance per build** (issue #353) — one pipeline goldmark instance is created per build in `Build()`, after `createEngine` returns and after render hook discovery. Stored on `RenderContext.Goldmark` (`goldmark.Markdown`). Fully configured with hooks, TemplateTags, Typographer, Unsafe, AutoHeadingID — everything from `cfg.Content.Markdown`. Hook discovery moves from inside `renderPages` to `Build()` so the goldmark instance is complete before rendering starts. `markdownify` keeps its own separate instance (no hooks, `TemplateTags: false`) initialized in `createEngine` via `InitMarkdownify`. Both instances read base config from `cfg.Content.Markdown` — they diverge on hooks and TemplateTags. `goldmark.Markdown.Convert` is safe for sequential reuse — no mutable state between calls.
- **Consolidated render function** (issues #353, #700) — single function `RenderMarkdown(source []byte, md goldmark.Markdown) ([]byte, []TOCEntry, error)`. No convenience wrappers — the old `RenderMarkdown(source, opts)` and `RenderMarkdownWithTOC(source, opts)` wrappers from #693 are deleted. All callers pass a pre-built goldmark instance via `CreateGoldmark(opts)`. Always returns TOC (the AST heading walk is negligible cost relative to the parse/render). `renderPages` uses it for `page.TOC`; callers that do not need it discard it with `_`. `CreateGoldmark` stays exported for tests and one-off use.

---

## 7. Assets

Alloy has no built-in asset pipeline. Files in `assets/` are copied to `_site/` like `static/` — no transformation, no fingerprinting, no optimization out of the box.

All asset processing is handled by plugins via the `onAssetProcess` lifecycle hook. This keeps the core simple and avoids half-implementing what dedicated tools (PostCSS, esbuild, Sharp) do better.

**Example plugin use cases:**

| Task | Plugin approach |
|---|---|
| CSS minification | PostCSS + cssnano (Node plugin) |
| CSS transforms | Lightning CSS (Node plugin) |
| JS bundling | esbuild/Rollup (Node plugin) |
| Image optimization | Sharp (Node plugin) |
| Fingerprinting | Content hash plugin (WASM or Node) |

### Asset references in templates

```liquid
<link rel="stylesheet" href="{{ 'css/main.css' | url }}">
<img src="{{ 'img/hero.jpg' | url }}">
```

The `url` filter resolves paths relative to `baseURL`.

---

## 8. Dev Server — Two Modes

Alloy's server has two modes. Both use the same built-in Go HTTP server, write to `_site/`, serve from `_site/`, and watch for changes. The difference is which pipeline phases run and how updates reach the browser.

### `alloy dev` — Dev Mode

The daily driver for active development.

- **Phase 1 only** — Liquid + Markdown → HTML with raw component tags. No SSR, no DSD, regardless of config. `Build()` is called with `BuildOptions{SkipSSR: true}` so Phase 2 is skipped even when `ssr:` is configured.
- **Components render client-side** — Browser loads component JS and renders them normally.
- **Full page reload** — A small dev client (injected in dev mode only) connects via WebSocket. Any file change triggers a rebuild of affected pages and sends `{"type": "reload"}` to the browser.

**Future: Signals-Based HMR.** The architecture should preserve surface area for granular hot module replacement in a future version — binding markers in template output, per-property DOM patching, CSS hot-swap, and component reconstruction without full reload. For v1, full page reload is sufficient. The WebSocket infrastructure and file watcher are the same foundation HMR would build on.

### `alloy serve` — Production Server

For verifying production output locally. Runs the same pipeline as `alloy build` but keeps serving.

- **Phase 1 + Phase 2 (if SSR configured)** — Same output as `alloy build`. If no `ssr:` in config, Phase 2 is skipped.
- **Full page reload** — No HMR, no signals. WebSocket sends `{"type": "reload"}` on any change.
- **Production-like output** — DSD, SSR'd components, no dev markers or injected scripts (other than the reload script).
- **Watches for changes** — Rebuilds on file changes and reloads the page.

### `alloy build` — No Server

Same pipeline as `alloy serve`: Phase 1 + conditional Phase 2. Writes to `_site/` and exits. No server, no watching. This is what you deploy.

### SSR Is Always Opt-In

SSR only runs (in `alloy serve` and `alloy build`) when explicitly configured:

```yaml
# alloy.config.yaml
ssr:
  command: "your-ssr-engine render"

# No ssr: key → no SSR ever, even in serve or build
```

Without an `ssr:` config block, `alloy serve` still works — it just serves Phase 1 output with full reload (useful for verifying templates, data cascade, and layouts without dev tooling).

### Server Lockfile — Concurrent Instance Detection (issue #1094)

When a stale `alloy serve` or `alloy dev` process is running in the background and a new instance starts in the same project directory, both processes watch the same files and write to the same `_site/` output directory. On file changes, the stale process runs a full `Build()` with `clean: true`, wiping `_site/`, while the new process runs `BuildIncremental()`, writing only changed pages. Most output files vanish silently. No errors appear in either console.

To detect this, both `alloy dev` and `alloy serve` write a server lockfile at `.alloy/server.lock` on startup and check for it before starting.

**On startup:**

1. Check for `.alloy/server.lock`
2. If it exists, read the contents (`{ pid, port, mode, startedAt }`)
3. Check if the PID is still alive (POSIX: `kill -0`; Windows: `os.FindProcess`)
4. If alive: **print a warning and continue** (don't block startup):
   ```
   warning: another alloy process (PID 4659, alloy serve on port 3003, started 2026-07-14 13:00:00) is watching this directory
   warning: concurrent instances writing to _site/ will cause missing pages and 404s
   warning: kill the other process with: kill 4659
   ```
5. If the PID is dead: remove the stale lockfile and proceed normally
6. If the lockfile is corrupt (invalid JSON): treat as stale, remove, and proceed
7. Write the new lockfile with the current process info

**Lockfile format** (`.alloy/server.lock`):

```json
{
  "pid": 4659,
  "port": 3003,
  "mode": "serve",
  "startedAt": "2026-07-14T13:00:00-04:00"
}
```

**On shutdown:** Read `.alloy/server.lock` and check the PID matches the current process before removing. If the PID doesn't match (another process overwrote the lockfile), leave it in place — the other process owns it. Remove via deferred cleanup and signal handler (`SIGINT`, `SIGTERM`).

**Why warn instead of refusing to start:** Users may intentionally run `alloy serve` (production preview) alongside `alloy dev` (development) if they use different output directories. Refusing to start would break that workflow. A prominent warning gives them the information to act without blocking legitimate use cases.

**Edge cases:**
- **Crash without cleanup**: The PID check handles this — a dead PID means the lockfile is stale and gets replaced.
- **PID reuse**: Unlikely in practice (PIDs cycle through tens of thousands). Not worth the complexity of a secondary process-name check.
- **Multiple projects**: Not an issue — each project has its own `.alloy/` directory.
- **CI/containers**: Not an issue — lockfile is per-project and PID check is local.
- **PID 0 and negative PIDs**: Treated as invalid/stale — no real process has PID 0, and negative PIDs are never valid. `CheckAndWarnLockfile` removes the lockfile and returns no warnings.
- **Cascade ownership**: Process A writes lockfile → Process B overwrites with its PID → Process A shuts down. Process A must NOT delete the lockfile because Process B owns it. The shutdown path reads the lockfile and only removes it if the PID matches the current process (`info.PID == os.Getpid()`).
- **Filesystem errors**: If `.alloy` exists as a regular file (not a directory), both `WriteLockfile` and `ReadLockfile` return errors. `WriteLockfile` fails at directory creation; `ReadLockfile` fails with a non-IsNotExist error that surfaces to the caller.

### `.alloy/page-manifest.json` (issue #1557)

After each build, and after each rebuild in `alloy dev`, Alloy writes `.alloy/page-manifest.json`: every page that build made, with its URL and the source file it came from. An editor or another tool reads it to open a page's source from its URL, or a page's URL from its file. Repeating Alloy's permalink rules can't do that for every page: template permalinks are only right when Alloy's Liquid renders them, pagination makes many pages from one file, and plugins can add pages and change permalinks.

```json
{
  "version": 1,
  "pages": [
    { "url": "/post/", "source": "content/post.md", "aliases": ["/old/"], "outputs": ["/post/index.json"] },
    { "url": "/tags/news/", "source": "layouts/tags.liquid" },
    { "url": "/team/", "source": "content/team.md" },
    { "url": "/team/page/2/", "source": "content/team.md" }
  ]
}
```

- **`version`** is `1`. The format is stable: a change that could break a reader raises it.
- **`url`** is the page's final URL, the same as `page.url`. Every entry has one: a page with `permalink: false` makes no output, so it isn't listed.
- **`source`** is always the file to edit to change the page, from the project root with forward slashes:
  - a page from a content file: that file, such as `content/team.md`, for each page pagination makes from it too;
  - a taxonomy's own pages, such as `/tags/`, `/tags/news/` and `/tags/news/page/2/`: the layout that renders them, as layout resolution found it. A taxonomy uses one layout for all its pages: `layouts/taxonomies/tags.liquid` or `layouts/tags.liquid` for `tags`, or the one its `layout` key names;
  - a page a plugin added in `onPagesReady`: that plugin's file, such as `plugins/inject.js`. Its `path` names no file.

  It's never `null`.
- **`aliases`** lists the page's aliases, and **`outputs`** the URLs of its other formats, such as `/post/index.json`. Each is left out when the page has none.
- **`lang`** is the page's language, on multilingual sites only.
- **The pages are the ones that build made,** so drafts are listed in `alloy dev` and not in `alloy build`. An incremental rebuild writes the whole list, including pages it didn't render again, and drops deleted pages.
- **The list is sorted by URL,** so identical builds write identical files.
- **Writing it:** to a temporary file in `.alloy/` that's then renamed, so a reader never sees half a file. A failed build leaves the last good file in place. An incremental rebuild can skip the write when the list didn't change.
- **There's no option or config key.** The file is written every time, like Alloy's other files in `.alloy/`, and is never copied to the output.

Docs: a row in the `.alloy/` table in `docs/content/getting-started/project-structure.md`, and the format, with the note that it's stable. A `minor` changeset.

### Shared Server Features (both modes)

- **File watcher**: `fsnotify` with 50ms debounce. Watches `content/`, `layouts/`, `data/`, `assets/`, `static/`, passthrough `from:` directories, and component source dirs. Both `alloy dev` and `alloy serve` must set up watchers — `alloy serve` is NOT a one-shot build.
- **Bulk change protection**: If many files change at once (e.g., `git checkout`), trigger a full rebuild instead of N incremental ones.
- **Rebuild handler by change type** (applies to both `alloy dev` and `alloy serve`):
  - `ContentChange`, `LayoutChange`, `DataChange` → pipeline rebuild (incremental in dev, full in serve)
  - `AssetChange` → recopy assets to `_site/`
  - `StaticChange` → recopy static files to `_site/`
  - `PassthroughChange` → targeted recopy: determine which passthrough mapping the file belongs to, compute relative path within `from:`, copy only that file to `_site/<to>/<relative-path>`. Applies to both dev and serve modes.
  - `ComponentChange` → SSR re-render of affected pages
  - All change types trigger a browser reload via WebSocket after the rebuild/recopy completes.
- **Passthrough targeted recopy** — `RecopyPassthroughFile(changedPath, cfg)` finds the matching passthrough mapping, computes the output path, and copies only the changed file. Does not re-run the pipeline or recopy the entire passthrough directory.
- **A file in more than one passthrough entry (issue #1761).** A changed or deleted file is copied or removed for each entry that takes it, as in a build. An entry that excludes the file, by its folder's name (`fonts`) or by a pattern (`fonts/**`), doesn't keep the others from getting it. Each copy is checked for conflicts by itself. Before #1761, only the first entry whose folder the file is in counted. A `patch` changeset.
- **Every form of `from` (issue #1782).** A changed or deleted passthrough file is copied or removed whatever way `from` is written: `vendor`, `vendor/`, `./vendor`, a pattern such as `./vendor/**/*.js`, or a single file such as `robots.txt`. A file in `static/` or `assets/` that an entry for a folder above it takes too, such as `from: .`, is copied for that entry as well. `alloy serve` does the same. Before #1782, `alloy dev` copied only for `vendor`, and neither command for a single file. A `patch` changeset.
- **`alloy dev` picks up `_data.yaml` edits (issue #1306)**: Adding, editing or deleting a `_data.yaml` or `_data.yml` in the content directory takes effect on the next incremental rebuild, with no restart. That rebuild re-renders every page in that folder and its subfolders; for the root `content/_data.yaml`, that is every page. If any `_data.yaml` can't be parsed, the cascade can't load: that rebuild warns and doesn't fail, and the pages it renders get no folder data, as in a fresh `alloy build`. The first rebuild that loads the cascade again (once the file is fixed) renders every page, once, so no page keeps the missing folder data. Whether a recovery is due follows what the build that rendered the pages saw, startup and full rebuilds included, not a later read of the files, which may already see the fix (issue #1324). Whenever a page is rendered, by a full or an incremental rebuild, it uses the folder data currently on disk, the same as a fresh `alloy build`. Pages elsewhere that show these pages through a collection or taxonomy are not re-rendered. That is the same as for a front matter edit today, and is part of the read-tracking work under "Future", not this rule. Before #1306, `alloy dev` read the cascade once at startup, so edits were ignored until a restart. #717 had fixed the same gap for `data/` only. A `_data.yaml` sits in the content directory, so the watcher reports it as a `ContentChange`, not a `DataChange`.
- **Dev mode (`alloy dev`)**: Writes to `_site/` and serves from there, same as serve mode. The difference is dev mode runs Phase 1 only (no SSR), includes drafts, and uses incremental rebuilds for faster iteration. Static, asset, and passthrough files are copied to `_site/` during the initial build and recopied on change. Content-colocated non-content files (SVGs, images, JS in `content/`) are also copied to `_site/` during the build, ensuring relative references like `<img src="./photo.png">` resolve correctly.
- **Serve mode (`alloy serve`)**: Writes to `_site/` and serves from disk. Production-like output including SSR. Must have the same file watcher setup as `alloy dev` — watches all directories, dispatches rebuilds by change type, triggers browser reload.
- **Build mode (`alloy build`)**: Always writes to `_site/`.
- **Port auto-increment**: If the requested port is occupied, the server tries up to 10 consecutive ports (e.g., 3000 → 3001 → … → 3009) before giving up with an error. A warning is logged for each skipped port (e.g., `[alloy] WARN Port 3000 in use, using 3001`). The startup message always shows the actual port. This matches the behavior of modern dev servers (Vite, Next.js) and reduces friction when multiple projects run simultaneously.
- **Auto-opens browser** (optional)
- **Colored terminal output** with build timing
- **Error overlay in browser** on build errors (file path, line number, code snippet). Disappears on next successful build.
- **Missing pages**: A request that doesn't match a file in the output directory gets Go's plain 404 (`http.NotFound`), in both `alloy dev` and `alloy serve`. The one exception: in `alloy dev`, while a build error is active, the 404 is an HTML page with the error overlay, and the status stays 404 (issue #1316). There is no custom 404 page: a `404.html` in the output is never served for a missing page. Hosting platforms (GitHub Pages, Netlify, Cloudflare Pages) serve a site's `404.html` themselves, and a site can still build one with `content/404.md` and `permalink: /404.html`. Earlier specs called for serving it (issue #109), but the server never did, and the requirement is withdrawn.

```
[alloy] 12:34:56 Serving at http://localhost:3000
[alloy] 12:34:58 Rebuilt 3 pages in 47ms (417 cached)
[alloy] 12:35:02 ERROR in layouts/blog/single.liquid:14
         Unknown filter "formattDate" — did you mean "formatDate"?
```

---

## 9. CLI Design

### Entry Point

`main.go` must call `cmd.Execute()` and exit non-zero on error. All command logic lives in `cmd/` — `main.go` is a thin entry point:

```go
package main

import (
	"os"

	"github.com/zeroedin/alloy/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
```

### Exit Codes

All CLI commands follow standard Unix conventions:
- **Exit 0** — command completed successfully
- **Exit 1** — command failed (invalid config, build error, missing resource, unknown command, etc.)

Scripts and CI pipelines rely on exit codes. The error return from `cmd.Execute()` must never be discarded.

### Commands

```
alloy init               # Scaffold a new project (no-op if config already exists)
alloy build              # Run pipeline (Phase 1 + Phase 2 if SSR configured), write _site/, exit
alloy dev                # Dev mode: Phase 1, full page reload, client-side components, drafts visible
alloy serve              # Production server: same pipeline as build, served locally, full reload
alloy version [--check]  # Print version; with --check, query GitHub for updates
alloy help               # Help text
```

#### `alloy init [directory]`

Scaffolds a complete starter project in the target directory (default: current directory).

- **Creates target directory** if it does not exist (`os.MkdirAll`).
- **No-op when a config file already exists.** Use `config.DetectConfigFile` to check all four extensions (`.yaml`, `.yml`, `.toml`, `.json`). Return `nil` (not an error) and print a message containing `"already exists"`. Do not create any directories or files.
- **Creates `alloy.config.yaml`** with at minimum `title` and `baseURL` (must pass `config.Validate`). When all structure directories are defaults, do not include a `structure:` block — the pipeline defaults handle it.
- **Creates six project directories**: the six `StructureConfig` paths (content, layouts, assets, static, data, plugins). The `components/` directory is only created when `--components` is specified or SSR is configured — it is not created by default since most sites don't use SSR. Uses the configured names if overridden via flags, otherwise the defaults.
- **Creates starter files**:
  - `layouts/default.liquid` — HTML5 shell (`<!DOCTYPE html>`) referencing `{{ page.title }}` in the `<head>`, injecting `{{ content }}` in the `<body>`, and linking to `/style.css`.
  - `content/index.md` — YAML frontmatter (`---` delimiters) with `title:` and `layout: default`.
  - `static/style.css` — non-empty CSS with minimal reset and readable styling.
- **Custom structure flags** (`--content`, `--layouts`, `--assets`, `--static`, `--data`): override the default directory names. Starter files are placed in the custom directories (e.g., `--content=pages` puts `index.md` in `pages/`). A `structure:` block is written to the config containing only non-default values — fields left at their default are omitted.
- **Nested directory creation**: `alloy init path/to/new-project/subdir` creates the entire directory tree.

```yaml
# Generated config (defaults — no structure: block)
title: "My Alloy Site"
baseURL: "http://localhost:3000"

# Generated config (with --content=pages --layouts=templates)
title: "My Alloy Site"
baseURL: "http://localhost:3000"
structure:
  content: "pages"
  layouts: "templates"
```

#### `alloy build`

Runs the full build pipeline and writes output to `_site/` (or the configured output directory).

1. Detect and load config file (via shared `loadRequiredConfig` helper in `root.go`). **If no config file is found, exit 1 with an actionable error** (issue #1239). The error format is: `"no alloy.config file found in <dir> (looked for alloy.config.{yaml,yml,toml,json}); use --config to specify a config file path: <underlying error>"` — wraps the detection error so permission failures and other causes are visible. When `--config` was explicitly passed and the file does not exist, the error is: `"config file not found: <path>"` — no `--config` suggestion (circular). Non-existent `--root` directories produce `"project directory not found: <path>"`. A config file is always required for `build`, `dev`, and `serve` — CLI flags are operational overrides, not a config replacement.
2. Apply CLI flag overrides via `config.MergeFlags` (`--output`, `--verbose`, `--quiet`).
3. If `--profile`, start pprof CPU profiling via `pipeline.StartProfiling(profileDir)`. Default `profileDir` is `.alloy/profiles`.
4. Call `pipeline.Build(cfg, pipeline.BuildOptions{Profile: profile})`. When `Profile` is true, `Build` records per-stage wall-clock timings in `BuildResult.StageTimings`.
5. If `--profile`, stop profiling (writes `cpu.prof` and `mem.prof` to `profileDir`), print stage timing table.
6. Print build summary: page count and duration (e.g., `Built 42 pages in 127ms`).
7. Exit 0 on success, exit 1 on any error.

#### `alloy dev`

Starts the development server with live reload. Phase 1 only, in-memory, drafts visible.

1. Load config via `loadRequiredConfig` (same error behavior as build — issue #1239).
2. Run initial build via `pipeline.Build(cfg, pipeline.BuildOptions{SkipSSR: true})` with `cfg.IncludeDrafts = true` (unless `--no-drafts`). Build persists cache to disk for subsequent incremental rebuilds.
3. Start HTTP server on `--port` (default 3000). If the port is occupied, auto-increment up to 10 consecutive ports. If all 10 are occupied, exit 1 with an error listing the range tried.
4. Start file watcher for live reload. On file changes, rebuild incrementally — only re-render changed/invalidated pages using the persisted build cache. Falls back to full rebuild for bulk changes (more than 10 file events in one batch that needs a rebuild; static, asset and passthrough files alone are only recopied, unless a plugin's `onFileChanged` returns `invalidateByDependency` paths or the last full build failed) or component changes. Always passes `SkipSSR: true`.
5. Once the file watcher runs (issue #1715), print startup message: `Serving at http://localhost:<actual-port>` (always shows the actual port, which may differ from `--port` if auto-increment kicked in).
6. Block until interrupted (Ctrl+C).

**Live reload behind an HTTPS proxy (issue #1556).** `alloy dev` serves plain HTTP and handles no certificates, but a reverse proxy, a tunnel or a hosted development environment can put HTTPS in front of it, so the page the browser sees is `https://`. Browsers block a `ws://` WebSocket from an `https://` page: the constructor throws, and the page never reloads. The live-reload script injected into each page (and into the 404 overlay page, issue #1316) therefore connects with the scheme that matches the page:

- **`wss://` when `location.protocol` is `https:`,** to `location.host`, port included. The proxy takes the `wss://` connection and passes it on to `alloy dev` as a plain WebSocket.
- **`ws://` otherwise,** as before. On `http://localhost` nothing changes.
- **Reloading is unchanged:** a `{"type":"reload"}` message reloads the page, and so does a dropped connection, after a second.

The proxy has to pass WebSocket connections to `/_alloy/ws` through. `wsUpgrader` accepts any origin, so a proxied connection isn't refused for its `Origin` header. The `alloy dev` docs say that it works behind an HTTPS proxy and that the proxy must pass WebSocket connections through.

#### `alloy serve`

Starts the production server. Same pipeline as `alloy build` but keeps serving with file watching. Writes to `_site/`, runs SSR if configured, excludes drafts.

1. Load config via `loadRequiredConfig` (same error behavior as build — issue #1239).
2. Run initial build via `pipeline.Build(cfg)` with `cfg.IncludeDrafts = false`.
3. Start HTTP server on `--port` (default 3000) with port auto-increment.
4. Start file watcher for live reload. On file changes, call `pipeline.Build(cfg)` — always full rebuild (no incremental in serve mode). Dispatch by change type: content/layout/data → pipeline rebuild, asset/static → recopy, passthrough → targeted recopy, component → full rebuild with SSR.
5. Print startup message.
6. Block until interrupted (Ctrl+C).

### `alloy.lock` (issue #1549)

`alloy.lock` records the Alloy version that built the site. It's generated, sits at the project root next to the config file, and is meant to be committed, so a fresh clone, CI and any hosted build see the same version. `.alloy/` doesn't fit, because it's machine-local and gitignored.

```yaml
alloy: 0.13.0
```

That's the whole file: one key, no other content.

- **No `alloy.lock`:** `alloy build` writes it with the running version, after a successful build. A failed build doesn't write it. `alloy dev` and `alloy serve` don't write a missing lock.
- **The same version as the lock:** everything works as before.
- **A different version, older or newer:** `alloy build`, `alloy dev` and `alloy serve` stop before building, with exit code 1. Nothing is written to the output, the last build's output stays, and the lock isn't changed. A pre-release (`0.13.0-rc1`) counts as different from its release. There's no prompt, with or without a terminal:

  ```
  This site was built with Alloy 0.12.1. You have 0.13.0.
  To build it with 0.13.0, run again with --update-lock.
  To use 0.12.1, see https://alloyproject.org/docs/upgrade/
  ```
- **`--update-lock`** on `alloy build`, `alloy dev` and `alloy serve` records the running version in `alloy.lock`, older or newer, and goes ahead. It's the only way the lock changes, other than writing a missing one.
- **A version that isn't a release number,** such as a binary built from source with a version like `dev`, skips the check with a warning that names `alloy.lock`, and doesn't write the file.
- **An Alloy from before this feature** doesn't read `alloy.lock`, so it neither stops nor updates anything. The lock only protects a site from versions that have this feature.
- **`alloy init`** doesn't write it; the first `alloy build` does.

Versions are compared with `Masterminds/semver` (`internal/update`), ignoring a leading `v`. The upgrade link is `update.UpgradeURL`.

Docs: a page section on `alloy.lock` (what it records, committing it, and `--update-lock` in CI after an upgrade), the flag in `docs/content/cli/index.md`, and `alloy.lock` in `docs/content/getting-started/project-structure.md`. A `minor` changeset: existing sites get an `alloy.lock` on their next build and should commit it; after that, a build with a different Alloy stops until it's run with `--update-lock`. This ships last of the specs from #1552 to #1561, so sites don't need `--update-lock` for each of them.

### Flags

```
--config, -c       Path to config file (default: alloy.config.yaml)
--root, -r         Project root directory (default: config file's directory)
--output, -o       Output directory (default: _site)
--verbose, -v      Verbose logging
--quiet, -q        Suppress output
--port, -p         Server port (default: 3000) — alloy dev and alloy serve
--no-drafts        Hide draft content (alloy dev only, drafts visible by default)
--refetch          Bypass source cache TTL, fetch fresh data — alloy build, alloy dev and alloy serve
--profile          Enable per-stage timing breakdown and pprof CPU/memory profiling — alloy build only
--profile-dir      Directory for profile output (default: .alloy/profiles) — requires --profile
--update-lock      Record the running Alloy version in alloy.lock and go ahead — alloy build, alloy dev and alloy serve (issue #1549)
--check            Check for newer version — alloy version only
--no-update-check  Skip the update check for this run, whatever updateCheck says (issue #1552)
--base-url         Override baseURL for this run — alloy build, alloy dev and alloy serve (issue #1555)
```

**`--base-url` (issue #1555).** One site is often built for more than one address: production, staging, a branch preview, a phone on the local network. `baseURL` holds one of them, so `--base-url` replaces it for one run of `alloy build`, `alloy dev` or `alloy serve`:

```sh
alloy build --base-url https://staging.example.com
alloy dev --base-url http://192.168.1.20:3000
```

- **It replaces `baseURL` everywhere the run uses it:** `site.baseURL`, the `url` and `absolute_url` filters, and the sitemap. A run with `--base-url X` builds exactly what a config with `baseURL: X` builds, a path such as `https://example.com/blog` included.
- **Plugins see it.** The config passed to `onConfig` has the option's value as `baseURL`, since that's the site's address for this run. `baseURL` stays outside the `onConfig` mutable allowlist.
- **It follows the config key's rules:** it must start with `http://` or `https://`. Any other value stops the command, before anything is built, with an error that names `--base-url` and the value.
- **The config still needs a valid `baseURL` of its own.** The option overrides it and doesn't stand in for a missing one: a config without `baseURL` fails as it does today, with or without the option. So the config is validated before the option is applied.
- **The config file isn't changed.** `alloy dev` and `alloy serve` don't reload the config while they run, so the value holds for the whole run.
- **Without the option,** nothing changes.
- Docs: the option in `docs/content/cli/index.md`, a note on the `baseURL` row in `docs/content/configuration/index.md`, and the `url` and `absolute_url` filters. A `minor` changeset.

### JSON Schema for the config and front matter (issue #1548)

Alloy publishes [JSON Schemas](https://json-schema.org/) (draft 2020-12) for the config file and the built-in front matter fields. Code editors use them to autocomplete and check `alloy.config.yaml` and front matter (VS Code's YAML extension, Taplo for TOML), and tools that drive Alloy can build forms from them.

**How to get them:**
- `alloy schema config` and `alloy schema front-matter` print them, for the installed version. Any other argument fails, naming the two.
- Each release adds them to the docs site at `https://alloyssg.dev/schema/v<version>/config.json` and `front-matter.json`, which is each schema's `$id`. They're made with the released binary's `alloy schema` and added in the release notes PR. Listing them in SchemaStore, so editors match `alloy.config.*` with no setup, can come later.

**The config schema:**
- `"title": "Alloy config (v<version>)"`.
- **Generated from the config structs** (`internal/config/config.go`), so it can't drift. Every key the config reads has an entry with its type, its default where it has one, and a one-line description. A test walks the structs and fails when a key has no entry or no description.
- **Values that take more than one form** use `oneOf`: `plugins.workers` is an integer or `"auto"`; `sitemap` is `false` or an object; a taxonomy is a bare declaration or an object.
- **Objects with fixed keys reject unknown keys** (`additionalProperties: false`), at the top level too, so a typo such as `plugins.timout` is flagged before a build runs. Maps keyed by the site's own names (`sources`, `taxonomies`, `languages`, `collections`) take any name.
- **Experimental features** (`ssr`, `structure.components`) carry `"x-alloy-experimental": true`.
- **Descriptions** live with the config code. A test checks that every top-level key is named in `docs/content/configuration/index.md`, so the docs and the schema describe the same keys.
- New keys, such as `timezone` (#1553), `sources.<name>.headers` (#1559) and `links` (#1561), are covered as soon as they're in the structs.

**The front matter schema:** the built-in fields (`title`, `date`, `layout`, `permalink`, `slug`, `description`, `summary`, `tags`, `draft`, `publishDate`, `expiryDate`, `aliases`, `outputs`, `sitemap`, `pagination`), each with a description. Written by hand, since front matter has no single struct. Custom fields stay allowed.

**Checked with a standard validator:** every `go test` compiles both schemas with `santhosh-tekuri/jsonschema` (v6, which passes the official JSON Schema test suite for draft 2020-12), and checks that the docs site's own `alloy.config.yaml` is valid, a typo isn't, and a page with built-in and custom fields is valid. It's a test-only dependency, so no Node is needed anywhere: editors read the schema themselves, and Alloy checks the config in Go as before.

Docs: the command in `docs/content/cli/index.md`, and on the configuration page, how to add the schema to an editor (for example `# yaml-language-server: $schema=https://alloyssg.dev/schema/v0.13.0/config.json`). The release checklist in `CLAUDE.md` gets the step that adds the release's schema files. A `minor` changeset.

**Empty values (issue #1733):** the config schema rejects an empty value where the build stops for one: `title`, `watch[].from` and `passthrough[].from`. `baseURL` already has a pattern.

**More empty values (issue #1759):** the same goes for a path in `data.files`, a source's `url`, `endpoint` and `plugin`, and `ssr.command`. `ssr` needs a `command`. A source that leaves its `url`, `endpoint` or `plugin` out still passes the schema, since which one it needs depends on its `type`; the build stops for it.

### Build Progress Output

Build progress is displayed differently based on the output context and verbosity flags:

**Default (TTY — interactive terminal):**

A progress bar showing the current pipeline stage, percentage, page count, and the file being processed. The progress line overwrites itself (carriage return) for a clean single-line display. The final summary line persists after the build completes.

```
[alloy] Discovering content... 480 pages found
[alloy] Rendering    [=========================] 100% (480/480)
[alloy] Layouts      [=========================] 100% (480/480)
[alloy] Transforms   [=========================] 100% (480/480)
[alloy] Writing      [=========================] 100% (480/480)
[alloy] Built 480 pages in 12.3s
```

Pipeline stages shown in order:
1. **Discovering** — content discovery + front matter extraction. Total is unknown at start (discovery produces the count). Shown as a single-line message: `[alloy] Discovering content... 480 pages found` — not a progress bar.
2. **Rendering** — Markdown → HTML + content template rendering (Pass 1b)
3. **Layouts** — layout chain resolution and rendering (Pass 2)
4. **Transforms** — post-render hooks (`onPageRendered`, `onFormatRendered`). Reports per-page even with worker pools (#491).
5. **SSR** — Phase 2 SSR (only shown when `ssr:` is configured and pages have custom elements)
6. **Writing** — output files to `_site/`

For stages with a known total, each shows `[stageName] [progress bar] percentage (current/total) currentFile`. For stages where the total is unknown (discovery), a message-style output is used instead. The progress bar width adapts to terminal width. The current file name is truncated if it would exceed the terminal width.

**Default (non-TTY — piped output, CI/CD):**

No progress bar, no carriage returns. Only the final summary line:

```
[alloy] Built 420 pages in 1.8s
```

This keeps CI logs clean. Errors still print normally.

**`--verbose` flag:**

Per-file output replaces the progress bar. Each line shows the stage, file path, and per-file timing:

```
[alloy] render content/index.md (12ms)
[alloy] render content/blog/first-post.md (8ms)
[alloy] render content/blog/second-post.md (6ms)
[alloy] ssr    content/components/card.md (45ms)
[alloy] write  _site/index.html
[alloy] write  _site/blog/first-post/index.html
[alloy] Built 420 pages in 1.8s
```

Useful for identifying slow pages or debugging build issues. No progress bar — per-file lines and carriage-return progress bars would produce messy output.

**`--quiet` flag:**

No output at all except errors. Not even the summary line. Exit code communicates success/failure.

**Dev/serve mode — initial build:**

The initial `pipeline.Build()` called by `alloy dev` or `alloy serve` must attach a progress reporter using the same flag-based logic as `alloy build`:
- `--quiet` → nil
- `--verbose` → `VerboseProgress`
- default → `TTYProgress` if terminal, nil if piped

This is where the progress bar is most valuable — the user is watching the terminal waiting for the server to start. Without it, there is no output between running the command and seeing `Serving at http://localhost:3000`.

```
[alloy] Discovering content... 420 pages found
[alloy] Rendering  [========>                ] 34% (142/420) content/blog/my-post.md
[alloy] Built 420 pages in 1.8s
Serving at http://localhost:3000
```

**Dev mode — incremental rebuilds:**

Incremental rebuilds via `BuildIncremental()` (used by `alloy dev`) are typically 1-3 pages and complete in under 100ms. A multi-stage progress bar would be visual noise. `BuildIncremental()` only calls `Summary` on the reporter — no `StartStage`, `Update`, or `EndStage`:

```
[alloy] 12:34:58 Rebuilt 3 pages in 47ms (417 cached)
```

The timestamp prefix is added by the reporter's serve-mode `Summary` implementation, not by the pipeline.

Full rebuilds triggered by config changes or bulk file changes (more than 10 file events in one batch that needs a rebuild) go through `Build()`, not `BuildIncremental()`, and show the full multi-stage progress bar.

#### `--root` flag behavior

By default, `ProjectRoot` is the directory containing the config file. The `--root` flag overrides this, setting `ProjectRoot` to the specified directory instead. All relative `structure:` paths and `build.output` resolve against `ProjectRoot`.

This is essential for CI/CD environments where the config file may live in a subdirectory (`deploy/production.yaml`) but the working directory is the project root:

```yaml
# Without --root: requires ../content, ../layouts, etc. in structure: overrides
alloy build --config deploy/production.yaml

# With --root: clean config, paths resolve from CWD
alloy build --config deploy/production.yaml --root .
```

When `--root` is not provided, the existing behavior is preserved: `ProjectRoot = filepath.Dir(configPath)`.

### Version Update Check (issue #1071)

Alloy can check for newer versions via the GitHub Releases API. Two mechanisms:

**Explicit check — `alloy version --check`:**

The `--check` flag on the `version` command queries the API and reports the result:

```
# Up to date:
alloy v0.4.2 (up to date)

# Update available:
alloy v0.4.2
Update available: v0.4.2 → v0.5.0
Upgrade: https://alloyssg.dev/upgrade/

# Check failed (network error, rate limit):
alloy v0.4.2
Update check failed: <error message>
```

The upgrade link is the upgrade page on the project's docs site, `https://alloyssg.dev/upgrade/`. A released binary keeps its link forever, so that page must stay at that address. Before issue #1586 it was a domain that isn't the project's.

The `--check` flag always hits the API — no caching. Without `--check`, the command prints the version and exits (existing behavior). Comparison uses semantic versioning (strip `v` prefix, compare major.minor.patch). Pre-release versions (e.g., `v0.5.0-rc1`) are considered older than the corresponding stable release. A failed check prints the error but exits 0 — it is not a build error.

**Passive notification — `updateCheck: true` in config:**

```yaml
# alloy.config.yaml
updateCheck: true    # default: false
```

When enabled, `alloy dev` and `alloy serve` perform a background update check on startup. If a newer version exists, a single notification line appears after the server startup message:

```
Serving at http://localhost:3000
Update available: v0.4.2 → v0.5.0 — https://alloyssg.dev/upgrade/
```

Design constraints:
- Default is `false` — no outbound network request without explicit opt-in
- **`alloy build` never checks**, regardless of the config value — it is the CI command
- The check runs in a background goroutine — never blocks server startup
- Network errors, rate limits, and timeouts are silently swallowed — the user sees nothing
- If the user is already on the latest version, nothing is printed
- Suppressed by `--quiet`
- Turned off for one run by `--no-update-check`, whatever the config says (see below)

**`--no-update-check` (issue #1552).** A global flag that turns the passive check off for one run. It's for runs where the person running Alloy isn't the site's author, or where a request at startup isn't wanted: hosted previews, CI, and scripts that start `alloy dev` or `alloy serve`. The config file belongs to the site, so editing it to turn the check off isn't an option there.

| Config `updateCheck` | `--no-update-check` | Result |
|---|---|---|
| `true` | given | No check |
| `true` | not given | Check |
| `false` or not set | given | No check |
| `false` or not set | not given | No check |

- **With the flag, `alloy dev` and `alloy serve` make no request to GitHub, read and write no update cache, and print no "Update available" line.** It overrides the config as `--output` overrides `build.output`.
- **It's a persistent flag on the root command,** so every command takes it and a script can pass it to any of them. Only `alloy dev` and `alloy serve` have a passive check for it to turn off: `alloy build` never checks, and on `alloy init` it does nothing.
- **`alloy version --check` still checks.** That is an explicit check, asked for on the command line, and the flag doesn't stop it.
- **There's no flag that turns the check on.** The config is the only way to turn it on.
- Docs: a row in the flag table in `docs/content/cli/index.md`, and a note under `updateCheck` in `docs/content/configuration/index.md` that the flag overrides it. A `minor` changeset.

**Cache:** Results are cached at `~/.config/alloy/update-check.json` (respects `XDG_CONFIG_HOME`). Cache TTL is 24 hours. `--check` always bypasses the cache for reads (always fetches from the API) but writes the result to the shared cache file. Passive checks (`alloy dev`/`alloy serve`) read the cache first and only fetch from the API when the TTL has expired, then write the result. Cache errors (corrupt JSON, permission denied) are silently ignored — treated as cache miss.

---

## 10. Performance Architecture

### Concurrency Model
- **Worker pool**: `runtime.NumCPU()` goroutines for file processing
- **Pipeline stages**: Each stage uses channels to pass work to the next
- **Template caching**: Parse templates once at startup, reuse compiled templates for every page render (liquidgo's parse-once/render-many)
- **Data caching**: Global and directory data loaded once, shared across all page renders (read-only after assembly)
- **Template context**: building one page's template context costs the same whatever the size of the site. `site.pages` is built on first read, at most once per render pass (issue #1360, see "`site.pages` is built only when a template reads it")

### Caching Strategy
- `.alloy/` directory stores build cache
- `cache.json`: Content hashes for incremental detection
- `templates.cache`: Pre-parsed template ASTs (if serializable)
- `assets.cache`: Processed asset hashes

### Memory Management
- Stream large files rather than loading entirely into memory
- Limit concurrent file I/O to prevent fd exhaustion
- Reuse byte buffers via `sync.Pool` for template rendering

### Performance Targets (Aspirational)

These are goals, not guarantees. Actual performance depends on page complexity, number of components, plugin overhead, and SSR cost. Prior experience with golit as an 11ty plugin showed heavier pages taking 2-3 seconds — though much of that overhead was likely 11ty's data cascade and build pipeline, which Alloy's architecture is designed to eliminate.

- **1,000 pages (no SSR)**: < 5 seconds full build
- **1,000 pages (with SSR)**: < 10 seconds full build
- **Single file change (dev)**: < 200ms incremental rebuild
- **Cold start to first serve**: < 3 seconds

**Per-stage budgets** (diagnostic targets for 1,000 pages, no SSR):

| Stage | Budget | Notes |
|---|---|---|
| Config + discovery | < 200ms | Walk dirs, collect files, parse config |
| Front matter extraction | < 200ms | Parallel across workers |
| Data cascade assembly | < 100ms | Shared data loaded once, front matter per-file |
| Markdown rendering | < 500ms | goldmark, parallel across workers |
| Template rendering | < 1s | Parse once, render many — bulk of the work |
| Plugin hooks | < 2s | Dominated by Tier 3 IPC if present |
| Output writing | < 500ms | Parallel file writes |

These are guidelines for profiling, not hard limits. If a build exceeds the overall target, per-stage timing helps identify the bottleneck.

---

## 11. Testing Strategy — TDD (Red-Green-Refactor)

### Framework: Ginkgo + Gomega + testify mocks

### Tests must be falsifiable in every environment they run in (issue #1256)

A test whose setup cannot produce the condition it asserts is not a test. It either fails for the setup — indistinguishable from a real regression — or passes while covering nothing.

**Do not gate a failure path on filesystem permissions.** `chmod 0000` does not make a file unreadable for uid 0. Run as a normal user, the read genuinely fails, the failure path executes, and the test passes with real coverage. Run as root — containers, devcontainers, any CI image that does not drop privileges — the read succeeds, so the test fails *and* the path it exists to cover never runs. The same test is load-bearing in one environment and worse than absent in the other, and nothing in the test says which you are getting.

Know where your suite actually runs before relying on this. This repository's CI is `ubuntu-latest` with no `container:` directive, so it executes as the non-root `runner` user and permission-based tests do pass there — which is exactly why two of them sat red for local and container runs without anyone treating it as urgent.

To make a file that exists but cannot be opened, bind a **unix socket** at the path. It is uid-independent, it `stat`s cleanly — so a handler that stats before reading still routes it as a file rather than 404ing — and opening it fails with `no such device or address`. Measured as uid 0, for a handler asserting 500 on a read failure:

| Construct | Result |
| --- | --- |
| `chmod 0000` file | 200 — the read succeeds, path never runs |
| Directory in place of the file | 404 — routed as a directory |
| Dangling symlink | 404 — fails at `stat`, before the read |
| **Unix socket** | **500** — reaches the read and fails there |

Pick the construct that fails at the same operation the real defect would. A dangling symlink fails at `stat` and a socket fails at `open`; for a test covering an open failure, only the socket exercises the intended line.

**A skip is not a substitute.** Guarding a permission-based test with `if os.Geteuid() == 0 { Skip(...) }` turns it green in exactly the environments where it silently provides no coverage. If a permission-flavoured variant is genuinely wanted, it belongs *alongside* a case that always runs, never in place of one.

**A standing known-red test is a defect in its own right.** Two of these were carried for several PRs as "pre-existing, unrelated" — accurate each time, and corrosive: a permanently red pair trains everyone to skim the failure list, which is when a real regression gets waved through.


- **Ginkgo**: BDD-style test structure (Describe/Context/It) that mirrors the spec document
- **Gomega**: Expressive matchers (Expect/To/Equal/ContainSubstring)
- **testify/mock**: Mock interfaces (SSREngine, TemplateEngine, Node bridge)
- **ginkgo watch**: Auto-runs tests on file save for tight red-green feedback loop

### TDD Workflow

Every spec section becomes a test suite. Write tests FIRST from the spec, then implement until green:

```
1. Read a requirement from PLAN.md
2. Write a failing test (red)
3. Implement the minimum code to pass (green)
4. Refactor
5. Repeat
```

### Test Organization

```
alloy/
├── internal/
│   ├── config/
│   │   ├── config.go
│   │   └── config_test.go          # Ginkgo suite
│   ├── content/
│   │   ├── discovery.go
│   │   ├── discovery_test.go
│   │   ├── frontmatter.go
│   │   ├── frontmatter_test.go
│   │   ├── markdown.go
│   │   └── markdown_test.go
│   ├── cascade/
│   │   ├── merge.go
│   │   └── merge_test.go
│   ├── template/
│   │   ├── engine.go
│   │   ├── engine_test.go
│   │   ├── layout.go
│   │   └── layout_test.go
│   ├── validation/
│   │   ├── conflicts.go            # Output path conflict detection
│   │   └── conflicts_test.go
│   ├── pipeline/
│   │   ├── build.go
│   │   └── build_test.go
│   ├── ssr/
│   │   ├── scanner.go              # Component scan + dedup
│   │   ├── scanner_test.go
│   │   ├── engine.go               # SSREngine interface
│   │   ├── depgraph.go             # Component dependency graph
│   │   └── depgraph_test.go
│   ├── plugin/
│   │   ├── wasm.go                 # Tier 2 WASM runtime
│   │   ├── wasm_test.go
│   │   ├── node.go                 # Tier 3 Node bridge
│   │   └── node_test.go
│   └── server/
│       ├── server.go
│       └── server_test.go
└── test/
    └── fixtures/                   # Test sites for integration tests
        ├── minimal/                # 3-page site
        ├── cascade/                # Tests data cascade merging
        ├── components/             # Tests SSR pipeline
        └── large/                  # Generated 1000+ pages for benchmarks
```

### Test Categories

**Unit tests** (per package, fast, mocked dependencies):
```go
var _ = Describe("Data Cascade", func() {
    Describe("merge rules", func() {
        It("deep-merges objects", func() { ... })
        It("replaces arrays", func() { ... })
        It("front matter wins over directory data", func() { ... })
    })
})
```

**Integration tests** (cross-package, use test fixture sites):
```go
var _ = Describe("Build Pipeline", func() {
    It("builds a minimal site end-to-end", func() {
        result := Build("test/fixtures/minimal")
        Expect(result.OutputDir).To(BeADirectory())
        Expect(filepath.Join(result.OutputDir, "index.html")).To(BeARegularFile())
    })
})
```

**Benchmark tests** (performance targets from spec):
```go
func BenchmarkBuild1000Pages(b *testing.B) {
    for i := 0; i < b.N; i++ {
        Build("test/fixtures/large")
    }
}
// Target: < 1 second for 1000 pages
```

### Key Dependencies

| Dependency | Purpose | License |
|---|---|---|
| `github.com/onsi/ginkgo/v2` | BDD test framework | MIT |
| `github.com/onsi/gomega` | Matcher library | MIT |
| `github.com/stretchr/testify/mock` | Interface mocking | MIT |

---

## 12. Implementation Phases

### Phase 1 — Foundation
- [ ] Initialize Go module (`go mod init`)
- [ ] CLI skeleton (`alloy init`, `alloy build`, `alloy dev`, `alloy serve`, `alloy version`, `alloy help`)
- [ ] Config file loading (YAML, TOML, JSON — detected by file extension)
- [ ] Content discovery (walk `content/` directory, collect files)
- [ ] Front matter extraction (YAML `---`, TOML `+++`, JSON `{` — detected by delimiter)
- [ ] Markdown rendering (goldmark with template tag auto-detection extension for `{{ }}`/`{% %}` patterns)
- [ ] Liquid compatibility test suite (verify liquidgo covers needed features: `forloop.parentloop`, whitespace control `{%-`/`-%}`, `{% render %}` scoping, `tablerow`, error modes — low overhead, run early to surface gaps before building on the library)
- [ ] Basic Liquid template rendering (liquidgo)
- [ ] Output writing to `_site/`
- [ ] Static file handling (`static/` → `_site/` via file copy)
- [ ] Pre-build validation (output path conflict detection across all sources)

### Phase 2 — Content Model
- [ ] Data cascade (global → directory → front matter → computed)
- [ ] Data file loading (YAML, TOML, JSON, CSV in `data/` and `_data.*`)
- [ ] Layout lookup and resolution (front matter → permalink section convention → `default.liquid` fallback)
- [ ] Collections (sections, taxonomies)
- [ ] Taxonomy page generation (index + per-term pages, shared layout, `taxonomy` context object)
- [ ] Permalinks and URL generation (token system, front matter overrides, Liquid fallback, aliases)
- [ ] Pagination (paginated lists with `perPage > 1`, virtual pages with `perPage: 1`)
- [ ] Content lifecycle (draft — dev only, publishDate, expiryDate, summaries)
- [ ] Output formats (HTML, JSON, XML via template file extension)
- [ ] Auto-generated files (sitemap.xml with `sitemap: false` disable, feed.xml as opt-in templates)
- [ ] External data sources (built-in REST/GraphQL fetch, plugin source handlers, cache to `.alloy/fetch-cache/`)
- [ ] Passthrough copy (config-driven external directory mapping)
- [ ] i18n / multilingual (opt-in via `languages:` config, per-language content trees, shared layouts, translation linking)

### Phase 3 — SSR Pipeline
- [ ] SSR config parser (`ssr.command`, `ssr.mode`, `ssr.timeout`)
- [ ] Per-page SSR exec mode: spawn process per page, pipe HTML via stdin, read stdout
- [ ] Per-page SSR stream mode: persistent process, NUL-delimited stdin/stdout
- [ ] Per-page timeout: kill process after `ssr.timeout` (default 30s), report failing page
- [ ] Stream error recovery: restart process on crash/timeout, retry failed page once, skip on second failure
- [ ] Exec error isolation: failed page does not abort build, continue with remaining pages, report all failures
- [ ] Component tracking: scan pre-SSR HTML for custom element tags, record page-to-component mapping
- [ ] Component map persistence (`.alloy/components.json` — `pageToComponents`, `componentToPages`, `definitionHashes`)
- [ ] SSR cache: skip re-SSR for pages whose Phase 1 output hash is unchanged
- [ ] Component invalidation: rebuild pages using changed components (via `componentToPages` lookup)

### Phase 4 — Dev Experience
- [ ] Dev server (`alloy dev`) with file watching (fsnotify, 50ms debounce)
- [ ] WebSocket dev client for full page reload on file changes
- [ ] Production server (`alloy serve`) — same pipeline as build, served locally, full reload
- [ ] SSR engine process management in serve mode (spawn on start, kill on exit)
- [ ] Incremental builds with content-hash change detection
- [ ] Fine-grained invalidation (Phase 1 vs Phase 2 independence)
- [ ] Bulk change protection (many files at once → full rebuild instead of N incremental)
- [ ] `--no-drafts` flag (hide drafts in `alloy dev`)
- [ ] Error overlay in browser (file path, line number, code snippet)
- [ ] Error reporting in terminal (clear messages with file/line, colored output)

### Phase 5 — Plugin System
- [ ] Plugin directory scanning and file-extension routing (`.js` → QuickJS, `.wasm` → native WASM, `.js` with `runtime: "node"` → Node)
- [ ] Embedded QuickJS instance via wazero for JS plugins (Tier 2)
- [ ] WASM plugin loading via wazero for compiled plugins (Tier 2)
- [ ] Node bridge subprocess + length-prefixed JSON-RPC protocol (Tier 3, bring-your-own-Node, stderr → terminal)
- [ ] Event hook system (all lifecycle events: `onConfig` through `onBuildComplete`)
- [ ] Filter/shortcode registration from plugins (all tiers)
- [ ] Plugin timeout and caching (Node tier)
- [ ] Lit SSR Node plugin example (SSR via `onPageRendered` hook)
- [ ] Example plugins: word-count (JS/QuickJS), css-minifier (Node), custom-slugify (WASM)

### Phase 6 — Assets
- [ ] `assets/` directory copy to `_site/` (no built-in transforms)
- [ ] `onAssetProcess` hook integration (plugin-driven transforms)
- [ ] `url` filter for asset path resolution relative to `baseURL`

### Phase 7 — Production Hardening
- [ ] Benchmarking suite (1k and 10k page test sites, with and without SSR)
- [ ] Memory profiling and optimization (shared data by pointer, `sync.Pool` for buffers)
- [ ] CI/CD pipeline
- [ ] Release versioning via [changesets](https://github.com/changesets/changesets) (semver, changelogs, `THIRD_PARTY_LICENSES` generation)
- [ ] Documentation site (built with Alloy)
- [ ] WASM plugin authoring guide — complete examples in Rust, TinyGo, and AssemblyScript showing the `alloc`/`filter` ABI contract, compile commands, and working plugin tests

---

## Verification

After each phase, verify by:
1. `alloy build` on a test site with increasing page counts (10, 100, 1000)
2. `alloy dev` with live reload — change a file, confirm < 200ms incremental rebuild
3. Run `go test ./...` — all tests pass
4. Run `go build` — single binary, no CGo dependencies
5. Benchmark: `time alloy build` on 1000-page test site, target < 5s (no SSR), < 10s (with SSR)

---

## Key Dependencies

| Dependency | Purpose | License |
|---|---|---|
| `github.com/Notifuse/liquidgo/v5` | Liquid template engine | MIT |
| `github.com/yuin/goldmark` | Markdown → HTML | MIT |
| `github.com/fsnotify/fsnotify` | File watching (dev server) | BSD-3 |
| `github.com/spf13/cobra` | CLI framework | Apache-2.0 |
| `gopkg.in/yaml.v3` | YAML parsing | MIT |
| `github.com/BurntSushi/toml` | TOML parsing | MIT |
| `github.com/gorilla/websocket` | Live reload WebSocket | BSD-3 |
| `github.com/tetratelabs/wazero` | WASM runtime (Tier 2 plugins + embedded QuickJS) | Apache-2.0 |
| `github.com/bytedance/sonic` | JSON | Apache-2.0 |

### JSON library: sonic (issue #1815)

Alloy uses sonic v1.16.0 or later. On a Go version that sonic doesn't support, every `alloy` command prints two warnings before it starts, and JSON goes through Go's own, slower library. With v1.15.1 that was the case on Go 1.27, so for anyone who installs Alloy with `go install` and the newest Go.

**When a new Go version comes out**, sonic needs an update that supports it. sonic compiles code while it runs and uses private parts of Go, so before that update is merged:

- read sonic's changes as text before running any of it
- run the whole suite on the new Go version as well as on the one CI and the releases use

Tests: `test/integration/json_library_test.go`. It only fails when the tests themselves run on a Go version that sonic doesn't support.

### Licensing

Alloy is licensed under **MIT**. All dependencies use permissive licenses (MIT, BSD-3, Apache-2.0) that are compatible with MIT distribution.

**Requirements**: The compiled binary must bundle third-party license notices. Use `go-licenses` to collect and embed all dependency licenses into a `THIRD_PARTY_LICENSES` file included in every release. Apache-2.0 dependencies (cobra, wazero) also require including their NOTICE files if present. This should be automated as part of the release build process in CI.

---

## Future Features (Post-v1)

### Signals-Based HMR (Dev Mode)

Replace full page reload in `alloy dev` with granular hot module replacement. The v1 WebSocket and file watcher infrastructure is designed to support this upgrade path.

**Binding markers** — During dev-mode rendering, template outputs are tagged with data attributes:

```html
<h1 data-alloy="page.title">My Blog Post</h1>
<div class="content" data-alloy="page.content">
  <p>Rendered markdown...</p>
</div>
```

**Dev client** (~2-3KB, injected in dev mode only) connects via WebSocket and uses Preact Signals to reactively update bound DOM nodes:

```json
// Content change → patch in-place (no reload)
{"type": "patch", "updates": [{"bind": "page.content", "html": "<p>Updated...</p>"}]}

// Component source change → re-import module + reconstruct elements
{"type": "component-update", "tag": "ds-button"}

// CSS change → hot-swap stylesheet
{"type": "css", "path": "/assets/css/main.css"}

// Structural change (layout, config) → fallback to full reload
{"type": "reload"}
```

**Component updates** — When a component source file changes, the client re-imports the module with a cache-busted URL and reconstructs affected elements (remove from DOM, re-add with `cloneNode` to preserve light DOM/slots). No DSD or shadow root patching needed — the browser constructs the component fresh from its updated definition.

**Target rebuild costs by change type:**

| Change | Work done | Target time |
|---|---|---|
| Content file (.md) | Re-render 1 page, patch via WebSocket | ~10-50ms |
| Front matter | Re-render 1 page, patch bindings | ~10-50ms |
| Component source | No rebuild, just notify client | ~5-10ms |
| Stylesheet | No rebuild, hot-swap | ~5ms |
| Layout/template | Re-render affected pages, full reload | ~50-200ms |
| Data file | Re-render pages that read it, patch | ~20-100ms |
| Config | Full rebuild + reload | ~500ms+ |

### Data Read Tracking (TrackedDrop)

Track which data keys each page actually reads during template rendering, enabling precise incremental rebuilds when shared data changes. Without this, shared data changes (global data files, `_data.yaml`, collections) rebuild all potentially affected pages.

**Concept:** Wrap the template context in a proxy object that intercepts property access, records the key, and returns the value. After rendering, each page has a read set (e.g., `["site.title", "collections.blog"]`). On rebuild, only pages whose read set includes the changed data key are re-rendered.

**Challenge:** Requires liquidgo to route all property resolution through an interceptable interface rather than direct map access. liquidgo does not currently support this. Implementation would require forking liquidgo or contributing an upstream change to add a `Drop`-like interface with property access interception (similar to Ruby Liquid's `method_missing`). Go has no language-level equivalent of `method_missing`, so this must be an explicit library design choice.

**Impact:** At v1 performance targets (1,000 pages < 5s), full rebuilds on shared data changes are acceptable since they're infrequent. This becomes more valuable at scale (10k+ pages) or for sites with frequently-changing external data sources.

### Parallel-Safe Plugin Hooks

v1 plugin hooks are synchronous barriers — all pages batch through each hook before the next stage. This is simple and safe but can become a bottleneck when multiple Node plugins hook the same event across thousands of pages. Explore allowing hooks to declare themselves parallel-safe, enabling pipelining — start the next stage for pages that have already passed all hooks while earlier pages are still being processed.

### `alloy check` Command

A validation-only command that reuses Phase 0 logic without running a full build. Useful in CI to catch errors early. Could validate: front matter schemas, missing layouts, unused data files, output path conflicts, and taxonomy/collection integrity.

Broken internal links are checked on every build instead (issue #1561, below): links that come from templates and plugins only exist once pages are rendered, which a validation-only command never does.

### Broken internal links (issue #1561)

A link to a page that doesn't exist used to build without a word, usually after a page was deleted, moved or renamed. Now every `alloy build`, `alloy serve` build and `alloy dev` rebuild checks the links in the finished pages, after `onPageRendered`, so links from layouts, partials, shortcodes, data files and plugins count as well as those in Markdown.

**What's checked:** `<a href>`, `<img src>` and `srcset`, `<source src>` and `srcset`, `<link href>` and `<script src>` in HTML output. Other formats, such as RSS, and `#section` links checked against the `id`s on a page, come later.

**Which links are the site's:**
- a path (`/about/`) or a relative link (`about/`, `../about/`), resolved against the page's URL as a browser would;
- a full link that starts with the site's `baseURL` (with `--base-url`, the option's value, issue #1555).

Not checked: links to other sites, `mailto:`, `tel:`, `javascript:` and `data:` links, `//host` links, and a link that's only `#fragment`.

**With a `baseURL` path,** such as `https://example.com/docs`, a site link starts with `/docs/`, which is removed before checking. A root link outside it, such as `/elsewhere/`, belongs to something else on the host and isn't checked.

**Resolving:** the `?query` and `#fragment` are dropped and `%`-encoding is decoded. The path matches when the output has that file, or `<path>/index.html`. A link to a folder works with or without a trailing slash. A link to a file with one, such as `/logo.svg/`, goes nowhere: servers give 404 for it (issue #1719).

**Aliases (issue #1728):** an alias has its page's HTML at another URL, so a relative link can go nowhere from the alias only. That is a warning with the alias's URL and the page's file. A link with the same target from both counts once, for the page. `linkedFrom` in the page manifest doesn't list aliases.

**Valid targets:** every kind of output: pages, aliases, taxonomy and paginated pages, other formats (`/post/index.json`), and files from `static/`, `assets/`, passthrough and content folders.

**`links.ignore`** lists path prefixes the host serves itself, such as uploaded media or an API, which are never warned about:

```yaml
links:
  ignore: ["/api/", "/media/"]
  failOnBroken: true
```

**A broken link is a warning;** the build succeeds and the site is written. The terminal shows one warning per broken target, with how many pages link to it and each page by URL and source file:

```
warning: broken link to /team/, from 2 pages
  / (content/index.md): /team/
  /about/ (content/about.md): /team/
```

A target that is a draft, so it exists in `alloy dev` but not in `alloy build`, says `(a draft)`. In `alloy dev`, which builds drafts, such a link works and isn't warned about.

**Failing on broken links:** `alloy build --fail-on-broken-links`, for CI, or `links.failOnBroken: true` for every build of the site. Either one makes broken links fail the build with exit code 1, naming them as above. Without both, they stay warnings.

**For tools:**
- `.alloy/build-errors.json` (issue #1542) has a `warnings` list next to `errors`, with one entry per broken link: `{"stage": "links", "page": "content/about.md", "url": "/about/", "link": "/team/", "target": "/team/", "draft": false}`. `link` is as written; `target` is the resolved path within the site, `baseURL` path removed.
- `.alloy/page-manifest.json` (issue #1557) gives each page `linkedFrom`: the URLs of the pages that link to it, each once, sorted, left out when none. An editor can say "2 pages link to this one" before someone deletes it.

**In `alloy dev`,** an incremental rebuild checks every page's links, not only those it rendered again: deleting a page breaks links on pages that didn't change. Alloy keeps each page's links from its last render.

**In `alloy serve`,** a change to a static, asset or passthrough file only copies or removes it, and the links are checked after that too, as in `alloy dev` (issue #1684). A link that's broken now is a warning, or with `links.failOnBroken` an error that stops the server, as after a rebuild. A link that works again leaves `.alloy/build-errors.json`. Before #1684, only a build and a rebuild checked them.

**Cost:** a rough check of Alloy's own docs site (2,529 links on 55 pages) took 0.42 seconds in a script. The check runs in parallel with the page set and reads each output file once.

Depends on #1542 and #1557. Docs: the check, `links.ignore`, `links.failOnBroken` and `--fail-on-broken-links`, on the configuration and CLI pages. A `minor` changeset.


### ~~`alloy serve --preview` Flag Naming~~ (Resolved)

Resolved in #256: split into `alloy dev` (development) and `alloy serve` (production). The `--preview` flag is removed.

### ~~`alloy init` Scaffolding~~ (Resolved)

Resolved: `alloy init` now scaffolds a complete starter project — config, six directories, starter layout, content, and stylesheet. Custom structure flags (`--content`, `--layouts`, `--assets`, `--static`, `--data`) let users override directory names. Existing projects (any config extension detected) get a no-op instead of an error. See `alloy init [directory]` in the Commands section.

### Asset Exclude Globs

Section 7 defines no built-in ignore/exclude mechanism for assets — all filtering is delegated to the `onAssetProcess` plugin hook. In practice, every project has files that should never reach production output: OS metadata (`.DS_Store`, `Thumbs.db`), source maps (`*.map`), partial SCSS files (`_*.scss`), and build artifacts. Requiring a plugin for this is unnecessary friction.

**Proposed config:**

```yaml
build:
  assets:
    exclude: ["_*", ".DS_Store", "*.map", "*.scss"]
```

Glob patterns matched against the relative path within `assets/`. Matched files are skipped before `onAssetProcess` hooks fire — plugins never see them. This keeps the plugin hook focused on transformation while giving users simple declarative control over what gets copied. Every major SSG (Hugo, 11ty, Jekyll) provides equivalent functionality.

### ~~`--act-as-datetime` Flag (Time Travel for Dev Server)~~ (Specced)

Specced as `alloy dev --datetime` in issue #1554. See "`alloy dev --datetime` (issue #1554)" under "1f. Content Lifecycle".

### Reconsider Error Overlay Approach

The current spec (S8) defines an HTML error overlay injected into failed pages during `alloy dev`. While this is dev-mode only (never in `alloy build` or `alloy serve` output), injecting HTML the user didn't write raises concerns:

- Could interfere with component rendering and layout debugging
- Adds complexity to the dev server (HTML injection, error state tracking, overlay dismissal)
- Is opinionated — some developers prefer terminal-only errors and find overlays intrusive

Consider moving build failure reporting to terminal-only output, with structured error messages (file path, line number, code snippet, pipeline stage) displayed in the terminal where `alloy dev` is running. The WebSocket dev client could optionally `console.error()` the details in the browser's DevTools instead of rendering an overlay. This keeps the browser output clean and avoids injecting any HTML the user didn't author, while still surfacing errors where the developer can see them.

### Alternative Template Engine: pongo2

If `Notifuse/liquidgo` proves insufficient (missing features, upstream abandonment, incompatible architecture for TrackedDrop), evaluate [pongo2](https://pongo2.dev/docs/getting-started) as a replacement. pongo2 is a Go-native template engine implementing Django/Jinja2-style syntax. It shares the same delimiters as Liquid (`{{ }}` for output, `{% %}` for logic) but follows the Django template tradition instead of Ruby Liquid.

**Advantages over liquidgo:**
- 60+ built-in filters and 24 template tags out of the box
- Native template inheritance (`{% extends %}` / `{% block %}`) — Liquid lacks this
- Sandbox mode for safely rendering user-supplied templates
- Auto-escaping for XSS prevention
- MIT licensed, mature Go project

**Tradeoffs:**
- Django/Jinja2 filter syntax (`|filter:arg`) differs slightly from Liquid pipe syntax (`| filter: arg`)
- Not Shopify Liquid compatible — users coming from Jekyll/11ty would need to learn Django-style conventions
- Would require updating all layout examples in the spec and documentation

Since pongo2 and Liquid share delimiters, a migration would preserve the general look of templates while changing filter/tag semantics. This is a fallback option, not a planned switch.
