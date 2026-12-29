---
layout: doc
title: Data Files
nav_weight: 70
description: "Load YAML, JSON, TOML, or CSV files from the data/ directory and access them globally in templates via site.data."
---

Data files provide structured data that is available to every template on your site. Place YAML, JSON, TOML, or CSV files in the `data/` directory and access them through `site.data.*`.

```yaml
# data/navigation.yaml
main:
  - label: "Home"
    url: "/"
  - label: "Blog"
    url: "/blog/"
  - label: "About"
    url: "/about/"
```

{% raw %}
```liquid
<nav>
  {% for item in site.data.navigation.main %}
    <a href="{{ item.url }}">{{ item.label }}</a>
  {% endfor %}
</nav>
```
{% endraw %}

## Supported formats

| Extension | Parser | Result type |
|---|---|---|
| `.yaml`, `.yml` | YAML | Map (key order preserved; see [Key order](#key-order)) |
| `.json` | JSON | Map (key order preserved; see [Key order](#key-order)) |
| `.toml` | TOML | Map (key order preserved; see [Key order](#key-order)) |
| `.csv` | CSV | Array of maps (header row = keys) |

Each file is keyed by its filename without the extension. `data/team.yaml` becomes `site.data.team`, `data/products.json` becomes `site.data.products`.

## Directory structure

Subdirectories create nested namespaces. `data/nav/main.yaml` becomes `site.data.nav.main`. Nesting depth is unlimited.

```text
data/
├── navigation.yaml        # site.data.navigation
├── team.yaml              # site.data.team
├── products.json          # site.data.products
├── authors.csv            # site.data.authors
├── nav/
│   └── main.yaml          # site.data.nav.main
└── api/
    └── v2/
        └── endpoints.yaml # site.data.api.v2.endpoints
```

Empty subdirectories are silently skipped — they produce no key in the namespace.

A file and a non-empty directory sharing the same stem (e.g., `nav.yaml` alongside a `nav/` directory containing data files) produces a build error:

```text
Error: data directory /path/to/site/data: data file stem conflict: "nav.yaml" and directory "nav/" both produce key "nav"
```

### Accessing nested data

{% raw %}
```liquid
{% for item in site.data.nav.main.items %}
  <a href="{{ item.url }}">{{ item.label }}</a>
{% endfor %}
```
{% endraw %}

## Editing data in `alloy dev`

After you edit a data file, restart `alloy dev` to see the change on every page. Without a restart, only the pages that [paginate](/content/pagination/) over `site.data` update at once, and those for which a plugin names the file in [`addDependencies`](/hooks/#dependency-tracking). Any other page shows the new data the next time it renders, for example when you edit it or its layout.

`alloy build` and `alloy serve` always use the current data on every page, and so does `alloy dev` on a site with [`languages`](/configuration/#languages).

## Key order

**If order matters, use a list.** A list iterates in file order, with no special handling:

```json
// data/nav.json
{
  "sections": [
    { "id": "intro", "title": "Introduction" },
    { "id": "setup", "title": "Setup" },
    { "id": "usage", "title": "Usage" }
  ]
}
```

```liquid
{% raw %}{% for section in site.data.nav.sections %}
  <h2>{{ section.title }}</h2>
{% endfor %}{% endraw %}
```

This is the recommendation for navigation menus and anything else where the order you wrote is the order you want. It is unaffected by everything below.

### Map keys

Map keys come out in this order:

| Data | Key order |
| --- | --- |
| YAML, TOML, JSON objects | file order |
| Plugin return values | the order the plugin built them, but array-index keys such as `"2"` first |
| Lists (any format) | file order |

Every object in a YAML, TOML or JSON data file — at the top level or nested inside lists — is loaded into an ordered map that keeps the order you wrote, so renaming `nav.json` to `nav.yaml` no longer changes the order your keys come out in. Lists stay lists, and CSV files load as a list of rows, as the table above shows. Values returned from a plugin are ordered maps too, keeping the order the plugin inserted them. As in any JavaScript object, array-index keys, which are whole numbers from `"0"` to `"4294967294"` without leading zeros, come first, in numeric order, whatever order the plugin set them in. Every other key keeps the plugin's order, including `"4294967295"` and above, `"07"`, `"-1"` and `"1.5"`. A data file keeps every key in file order.

One exception: the `_data.yaml` directory cascade still sorts its keys. It has its own loader, and it merges each file into the one above it, which is not a thing key order survives.

If you need a specific order that is not alphabetical and not the file order, add a `weight` field and sort in the template — or, better, use a list.

### Inspecting a data file

To see what a data file actually loaded as, pipe it through [`json`](/templates/filters/#data-filters) rather than printing it directly — `{{ site.data.nav | json }}` renders `{"home":"/","products":"/products/"}`, in file order. Printing an object on its own, `{{ site.data.nav }}`, prints nothing.

For a larger file, pass an indent and wrap the output in `<pre>` so the line breaks show:

```liquid
<pre>{{ site.data.nav | json: 2 }}</pre>
```

```html
<pre>{
  "home": "/",
  "products": "/products/"
}</pre>
```

See [`json`](/templates/filters/#json) for the indent rules.

### Iterating maps

{% raw %}
A `{% for %}` loop over a map yields `[key, value]` pairs. Access them by index:

```liquid
{% for pair in site.data.sections %}
  <h2>{{ pair[0] }}</h2>  <!-- key: "intro", "setup", "usage" -->
  <p>{{ pair[1].title }}</p>
{% endfor %}
```

These come out in file order, for YAML, TOML and JSON alike. Dot access works for individual keys: `{{ site.data.sections.intro.title }}`
{% endraw %}

## CSV files

CSV files are parsed with the first row as headers. Each subsequent row becomes a map keyed by the header values:

```csv
name,role,github
Alice,Engineering Lead,alice
Bob,Designer,bob-designs
Carol,PM,carol-pm
```

Access in templates:

{% raw %}
```liquid
{% for person in site.data.authors %}
  <p>{{ person.name }} -- {{ person.role }}</p>
{% endfor %}
```
{% endraw %}

## Name collision detection

Data files are keyed by stem name (filename without extension). If two files share a stem, the build fails:

```text
Error: data directory /path/to/site/data: data file stem conflict: "team.csv" and "team.yaml" both produce key "team"
```

No silent overwrites, no priority system. Rename one file to resolve the collision.

## External data files

Files outside the `data/` directory can be mapped into the data namespace via config:

```yaml
# alloy.config.yaml
data:
  files:
    cem: "../custom-elements.json"
    tokens: "node_modules/@rhds/tokens/json/rhds.tokens.json"
```

Each key becomes a `site.data.*` entry. Paths are resolved relative to the project root:

{% raw %}
```liquid
<p>Schema version: {{ site.data.cem.schemaVersion }}</p>

{% for token in site.data.tokens.color %}
  <div style="background: {{ token.value }}">{{ token.name }}</div>
{% endfor %}
```
{% endraw %}

External data files support YAML, JSON, and TOML — the same formats as `data/` directory files except CSV. Pointing an external file at a `.csv` produces a build error. Use `data/` directory placement for CSV files.

External files share the same `site.data.*` namespace. Moving a YAML, JSON, or TOML file between `data/` and external config does not require template changes when the external mapping preserves the same key.

### Collision handling

If an external file key matches a `data/` directory file stem (e.g., `cem` key in config and `data/cem.json` on disk), the build fails with the same collision error. Choose external keys that do not conflict with filenames in `data/`.

External file not found is a build error -- not a warning, not silently skipped.

## External data sources

Alloy can fetch data from REST APIs and GraphQL endpoints at build time. Fetched data is injected into `site.data.*`, making it indistinguishable from local files in templates.

```yaml
# alloy.config.yaml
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
      { products { id, name, price, slug } }
    cache: 1800
    as: "products"
```

Access fetched data the same way as local files:

{% raw %}
```liquid
{% for post in site.data.posts %}
  <h2><a href="/blog/{{ post.slug }}/">{{ post.title }}</a></h2>
{% endfor %}
```
{% endraw %}

### Built-in types vs plugin sources

Built-in `rest` and `graphql` types are single-request fetchers. They send one HTTP request and parse the response. For anything more complex, use `type: "plugin"` with a Node plugin. The other kinds of plugin have no network access. See [Data Source Plugins](/plugins/node/#data-source-plugins).

| Capability | `rest` / `graphql` | `plugin` |
|---|---|---|
| Single GET | yes | yes |
| [Request headers](#request-headers), such as an API key | yes | yes |
| Pagination | no | yes |
| Custom HTTP methods | no | yes |
| Database access | no | yes |
| Multi-endpoint aggregation | no | yes |
| Retry / error handling | no | yes |
| Environment variables | in `headers` | yes |
| Requires Node.js | no | yes |
| Built-in caching | yes | yes |

### Request headers

A `rest` or `graphql` source can send request headers. Read a key from an environment variable with `${NAME}`, so the config holds only its name:

```yaml
sources:
  weather:
    type: "rest"
    url: "https://api.example.com/forecast"
    headers:
      Authorization: "Bearer ${WEATHER_KEY}"
    as: "weather"
```

```bash
WEATHER_KEY=abc123-demo-key alloy build
```

That sets the variable for one run. To keep it for every command in the same terminal, export it first:

```bash
export WEATHER_KEY=abc123-demo-key
alloy dev
```

On a host or in CI, set the variable in its settings. Alloy doesn't read a `.env` file. To write a literal `${`, use `$${`.

If a variable isn't set, or is empty, `alloy build` and `alloy serve` stop before sending any request:

```text
Error: source "weather": header "Authorization" needs the environment variable WEATHER_KEY, which isn't set or is empty
```

`alloy dev` prints a warning instead and leaves that source's data empty, so you can work on the rest of the site without the key.

Alloy keeps the value out of sight:

- It's only sent over `https://`, or to `localhost`. A redirect to another host drops all of the source's headers.
- Messages, `--verbose` output and saved copies don't show it. The one exception is a value shorter than 8 characters that the service repeats in its own error message.
- Templates can't read it. Plugins see `${WEATHER_KEY}` in the config, not the value.

A service can still send a key back in its reply, for a page to print. So after each build and rebuild, Alloy looks for the values in every file of the output. If it finds one of 8 characters or more, the build fails:

```text
Error: the output has the value of the environment variable WEATHER_KEY, which a source sends in its headers, in index.html
```

- **Put only secrets in variables.** The check can't tell a key from an ordinary word: with `X-Env: ${DEPLOY_ENV}` set to `production`, every page with that word fails the build. Write a value that isn't secret straight in the config.
- **A key that has to be in the page,** such as a browser key for a map, doesn't belong in `headers`. Put it in a data file or in front matter.
- **After you change a key,** a source with `cache` still uses its saved copy until that's too old. Run `alloy build --refetch` to fetch with the new key now.

### Caching

Set `cache` on a source to save a copy of its data in `.alloy/fetch-cache/`. Until the copy is that many seconds old, builds read it instead of fetching the source, so with `cache: 3600` two `alloy build` runs in a row make one request.

A source without `cache` is fetched on every build.

Changing a source's `url`, `endpoint`, `query` or `headers` fetches it again. Changing only the value of a variable in `headers` doesn't. A plugin source's copy is saved under the plugin's name, so changing the plugin's code doesn't fetch it again.

To fetch every source now and save fresh copies, add `--refetch`:

```bash
alloy build --refetch
```

`alloy serve` fetches its sources at startup and on each rebuild. `alloy dev` does so at startup and on each full rebuild. A source with a copy that isn't too old is read from the copy in both. In `alloy dev`, editing a data file reloads the data files and keeps every source as it was last fetched, without fetching it again, and `onDataFetched` and `onAfterValidation` run again on the result. A multilingual site is different: with [`languages`](/configuration/#languages) in the config, every rebuild in `alloy dev` is a full one.

### When a source fails

A source that can't be fetched fails the build, and the error names it:

```text
Error: source "posts": fetch HTTP 503 from https://api.example.com/posts.json
```

A `rest` or `graphql` request can take at most 30 seconds. A slower one fails the build too.

So does a GraphQL response with errors, even when it also has some of the data:

```text
Error: source "products": graphql response has errors: Cannot query field "nme" on type "Product".
```

And so does a `type` that isn't `rest`, `graphql` or `plugin`:

```text
Error: source "posts": unknown type "rset": use rest, graphql or plugin
```

A failed response is never saved, and a saved copy that is too old isn't used in its place. While a source is down:

- `alloy build` fails.
- `alloy serve` doesn't start, and a running one stops at the next rebuild that fetches the source.
- `alloy dev` keeps running and shows the error in the browser. Once the source is back, the next file change builds the site.

A source with a copy that isn't too old doesn't fail, because it isn't fetched, unless you pass `--refetch`.

To build the site without the data, use a [plugin source](/plugins/node/#data-source-plugins) that catches the error and returns a fallback. That needs Node.js.

### Combined with virtual pages

Fetched data feeds directly into [pagination](/content/pagination/) for page generation:

```yaml
# content/products.md
---
pagination:
  data: site.data.products
  as: product
permalink: "/products/{{ product.slug }}/"
---
<h1>{{ product.name }}</h1>
<p>{{ product.price }}</p>
```

One template plus an external data source generates pages at build time with no individual content files.

## Data in the cascade

Data files sit at the bottom of the [Data Cascade](/content/data-cascade/). Global data provides site-wide defaults that directory data (`_data.yaml`) and front matter can override.

```
1. Global data       ← data files (lowest priority)
2. Directory data    ← _data.yaml
3. Front matter      ← per-page (highest priority)
```

## Custom data directory

Override the default `data/` path in config:

```yaml
# alloy.config.yaml
structure:
  data: "./shared/data/"
```
