---
layout: doc
title: CLI Reference
nav_weight: 40
description: "The full Alloy CLI reference: build, dev, serve, init, and version commands with all flags and build modes."
---

Alloy ships as a single binary. All commands follow standard Unix conventions: exit 0 on success, exit 1 on failure.

```bash
alloy build
# [alloy] Built 34 pages in 53ms
```

## Commands

### `alloy build`

Runs the full build pipeline and writes output to `_site/` (or the configured output directory). This is what you deploy.

```bash
alloy build
alloy build --output dist
alloy build --config deploy/production.yaml --root .
alloy build --base-url https://staging.example.com
alloy build --verbose
alloy build --profile
alloy build --refetch
alloy build --fail-on-broken-links
```

Every page is rendered, every file is written. No incremental shortcuts -- the output is deterministic and complete. Any page failure aborts the entire build with no partial output. A [data source that can't be fetched](/content/data-files/#when-a-source-fails), or that has an unknown `type`, fails the build too.

A link within the site that goes nowhere is a warning, and the build still passes. With `--fail-on-broken-links` it fails the build. See [Broken links](#broken-links).

When `--profile` is passed, Alloy records per-stage wall-clock timings and writes `cpu.prof` and `mem.prof` to `.alloy/profiles` (or the directory specified by `--profile-dir`).

### `alloy dev`

Starts the development server with live reload. Phase 1 only, drafts visible.

```bash
alloy dev
alloy dev --port 8080
alloy dev --no-drafts
alloy dev --datetime 2027-03-01
```

```
Serving at http://localhost:3000
```

Key behaviors:

- **Drafts are visible by default.** Pages with `draft: true` appear in the dev server so authors can preview work in progress. Use `--no-drafts` to hide them.
- **Any date can be previewed.** `--datetime` shows the site as it will be, or was, at a given moment, so you can check a page before its `publishDate` or after its `expiryDate`. See [Previewing a date](/content/lifecycle/#previewing-a-date).
- **Incremental rebuilds.** After the initial build, file changes trigger incremental rebuilds -- only changed and invalidated pages are re-rendered. Template changes invalidate pages that use that specific template, not all pages.
- **Restart after editing a data file.** An edit in `data/` re-renders only the pages that [paginate](/content/pagination/) over that data, and those for which a plugin names the file in [`addDependencies`](/hooks/#dependency-tracking). Another page that prints it, such as one with a menu, keeps the old value until it renders again. Restart `alloy dev` to update every page. Rendering them all after each edit would be slow on a site with server-side rendering. A multilingual site needs no restart.
- **A multilingual site is rebuilt in full.** With [`languages`](/configuration/#languages) in the config, every rebuild is a full one. Each rebuild then also loads the plugins again, and fetches every [source without a `cache` time](/content/data-files/#caching) again.
- **Restart after editing a `_data.yaml`,** if other pages list the pages below it. The edit re-renders [the pages in its folder and below](/content/data-cascade/#directory-data-with--datayaml), but not a list elsewhere, and not the tag pages.
- **Build errors show in the browser.** After a failed rebuild, the error shows on every page, including pages that are missing because the build failed. Those still return 404, and every page reloads once the error is fixed.
- **A broken data file shows there too.** The rebuild doesn't fail: the pages keep the last good data, and the error stays until the file is fixed or deleted, whatever else you edit in the meantime. On a multilingual site the rebuild does fail: no page changes until the file is fixed.
- **A failed full rebuild is followed by a full one.** A full rebuild (the startup build, more than 10 changed files, a plugin or component change, or any rebuild of a multilingual site) empties `_site` before it renders, so when it fails most of the site is gone. The next rebuild is full too, whatever changed, so when it reports `rebuild complete` the whole site is back.
- **A conflict doesn't stop the server.** When two pages or files want the same address, `alloy build` [stops](/assets/passthrough/#output-path-conflicts). `alloy dev` shows the error in the browser and keeps running. If an edit caused the conflict, one of the two is at that address until you fix it, and the other pages work as before. If the conflict was there when you started `alloy dev`, nothing is built until you fix it: every page returns 404, or shows the site from your last build if `_site` still has it.
- **Live reload works over HTTPS.** `alloy dev` serves plain HTTP. If a reverse proxy, a tunnel or a hosted development environment puts HTTPS in front of it, pages still reload after a change. The proxy has to pass WebSocket connections to `/_alloy/ws` through to `alloy dev`.
- **Port auto-increment.** If the default port (3000) is occupied, Alloy tries up to 10 consecutive ports before failing.
- **Concurrent process detection.** Alloy writes a lockfile at `.alloy/server.lock` on startup. If another Alloy process is already watching the same directory, a warning prints with the conflicting PID, port, and a `kill` command. Startup continues -- it does not block or fail.

When a conflicting process is detected, the warning looks like this:

```
warning: another alloy process (PID 4659, alloy serve on port 3003, started 2026-07-14T13:00:00-04:00) is watching this directory
warning: concurrent instances writing to _site/ will cause missing pages and 404s
warning: kill the other process with: kill 4659
```

Stale lockfiles from crashed processes are automatically cleaned up on the next startup. The lockfile is removed on clean shutdown.

### `alloy serve`

Starts the production server. Same pipeline as `alloy build` but keeps serving with file watching.

```bash
alloy serve
alloy serve --port 4000
alloy serve --refetch
```

Key behaviors:

- **Full pipeline.** Runs the same pipeline as `alloy build`.
- **Excludes drafts.** Draft content is hidden, matching production behavior.
- **Writes to `_site/`.** Output is written to disk and served from there.
- **Full rebuilds on change.** File changes trigger a complete pipeline rebuild (no incremental mode in serve).
- **A build error stops the server.** Any error that fails `alloy build` stops `alloy serve` with exit code 1, whether it happens in the startup build, in a rebuild after a change, or as an output path conflict when a changed static, asset or passthrough file is copied. That includes a [data source that can't be fetched](/content/data-files/#when-a-source-fails), which `alloy serve` fetches again on each rebuild unless its saved copy is still in date. The server prints the error, removes its lockfile and exits. A rebuild that succeeds keeps it running.
- **Passthrough watching.** Changes to passthrough source directories trigger targeted file recopy, not full rebuilds.
- **Concurrent process detection.** Alloy writes a lockfile at `.alloy/server.lock` on startup. If another Alloy process is already watching the same directory, a warning prints with the conflicting PID, port, and a `kill` command. Startup continues -- it does not block or fail.

### `alloy init`

Scaffolds a complete starter project with a config file, directory structure, default layout, index page, and stylesheet.

```bash
alloy init
alloy init my-new-site
alloy init --content pages --layouts templates
```

If an Alloy config file already exists in the target directory, the command prints a message and exits without modifying anything.

The generated project structure:

```
my-new-site/
├── alloy.config.yaml
├── content/
│   └── index.md
├── layouts/
│   └── default.liquid
├── assets/
├── static/
│   └── style.css
├── data/
└── plugins/
```

Use the `--content`, `--layouts`, `--assets`, `--static`, `--data`, and `--plugins` flags to customize directory names. Custom names are written to the `structure:` block in the generated config:

```bash
alloy init --content pages --layouts templates
```

```yaml
# alloy.config.yaml
title: "My Alloy Site"
baseURL: "http://localhost:3000"
structure:
  content: "pages"
  layouts: "templates"
```

### `alloy version`

Prints the current version and exits.

```bash
alloy version
# alloy 0.5.0
```

With `--check`, Alloy queries the GitHub Releases API and compares the latest tag against the running binary:

```bash
alloy version --check
# alloy 0.5.0
# Update available: 0.5.0 → 0.6.0
# Upgrade: https://alloyssg.dev/upgrade/
```

If the running version matches the latest release, it prints `alloy 0.5.0 (up to date)`. Network errors print the version and a warning without failing.

#### Passive update notifications

Set `updateCheck: true` in config to receive a one-line notification when `alloy dev` or `alloy serve` starts and a newer version exists:

```yaml
# alloy.config.yaml
updateCheck: true
```

Alloy caches the result for 24 hours at `~/.config/alloy/update-check.json` (respects `XDG_CONFIG_HOME`) and runs the check in the background without blocking server startup. `alloy build` never checks for updates. Update checking defaults to off.

To turn the check off for one run, whatever the config says, pass `--no-update-check`:

```bash
alloy dev --no-update-check
```

Use it where a request to GitHub at startup isn't wanted, or where you can't edit the site's config, such as hosted previews and scripts. With it, Alloy makes no request and doesn't read or write its update cache. Every command takes the flag, so a script can pass it to any of them. `alloy version --check` still checks.

### `alloy schema`

Prints a [JSON Schema](https://json-schema.org/) for the config file or for front matter, for the version you have installed.

```bash
alloy schema config
alloy schema front-matter
```

The config schema has every key, with its type, default and description. It allows no other keys, so an editor can flag a typo: see [Check the config in your editor](/configuration/#check-the-config-in-your-editor). The front matter schema has the built-in fields, and allows your own.

Builds don't use the schemas. Each release also has both online, at `https://alloyssg.dev/schema/v<version>/config.json` and `front-matter.json`, from v0.13.0 on.

### `alloy help`

Prints usage information for all commands and flags.

## Flags

| Flag | Short | Description | Commands |
|---|---|---|---|
| `--config` | `-c` | Path to config file (default: `alloy.config.yaml`) | all |
| `--root` | `-r` | Project root directory (default: config file's directory) | all |
| `--output` | `-o` | Output directory (default: `_site`) | all |
| `--verbose` | `-v` | Verbose per-file logging | all |
| `--quiet` | `-q` | Suppress all output except errors | all |
| `--no-update-check` | | Turn off the update check for this run | all |
| `--port` | `-p` | Server port (default: 3000) | dev, serve |
| `--no-drafts` | | Hide draft content (drafts visible by default) | dev |
| `--datetime` | | Show the site as it is at this [date and time](/content/lifecycle/#previewing-a-date) | dev |
| `--refetch` | | Fetch every data source again, even one with a [saved copy](/content/data-files/#caching) | build, dev, serve |
| `--base-url` | | Override `baseURL` for this run | build, dev, serve |
| `--update-lock` | | Record this version of Alloy in [`alloy.lock`](/upgrade/#record-the-new-version), and build with it | build, dev, serve |
| `--profile` | | Enable per-stage timing and pprof profiling | build |
| `--profile-dir` | | Directory for profile output (default: `.alloy/profiles`) | build |
| `--content` | | Content directory name (default: `content`) | init |
| `--layouts` | | Layouts directory name (default: `layouts`) | init |
| `--assets` | | Assets directory name (default: `assets`) | init |
| `--static` | | Static directory name (default: `static`) | init |
| `--data` | | Data directory name (default: `data`) | init |
| `--plugins` | | Plugins directory name (default: `plugins`) | init |
| `--check` | | Check for newer version | version |

### Config file

`alloy build`, `alloy dev` and `alloy serve` read `alloy.config.yaml`, `.yml`, `.toml` or `.json` from the current directory. With none there, they fail with an error that names the directory, lists the file names Alloy looked for, and suggests `--config`. A `--config` path that doesn't exist fails with that path:

```text
Error: config file not found: nope.yaml
```

### `--root` flag

By default, `ProjectRoot` is the directory containing the config file. The `--root` flag overrides this, making all relative `structure:` paths and `build.output` resolve against the specified directory instead.

This is essential for CI/CD environments where the config file lives in a subdirectory:

```bash
# Config is in deploy/, but paths resolve from CWD
alloy build --config deploy/production.yaml --root .
```

### `--base-url` flag

Overrides the config's `baseURL` for one run. Use it to build one site for more than one address, such as production, staging or a branch preview, without editing the config:

```bash
alloy build --base-url https://staging.example.com
```

With `baseURL: https://www.example.com` in the config and `{{ page.url | absolute_url }}` in a layout, the page at `/about/` gets:

| Command | Output |
|---|---|
| `alloy build` | `https://www.example.com/about/` |
| `alloy build --base-url https://staging.example.com` | `https://staging.example.com/about/` |
| `alloy build --base-url https://example.com/preview` | `https://example.com/preview/about/` |

The value is used everywhere `baseURL` is: `site.baseURL`, the [`url` and `absolute_url` filters](/templates/filters/), the sitemap, and the config a plugin gets in [`onConfig`](/hooks/#onconfig). It must start with `http://` or `https://`, and it can include a path. Any other value stops the command:

```text
Error: invalid --base-url "staging.example.com": must start with http:// or https://
```

The config still needs its own `baseURL`. The flag overrides it, and doesn't stand in for a missing one.

#### Deploy previews

Most previews don't need the flag: a link such as `/about/` works at any address. Use it when a preview needs full addresses of its own, such as in a feed or a sharing image. Hosts put the preview's address in an environment variable. On Netlify:

```toml
# netlify.toml
[context.deploy-preview]
  command = "alloy build --base-url $DEPLOY_PRIME_URL"
```

On Cloudflare Pages, the variable is `$CF_PAGES_URL`. On Vercel, it's `$VERCEL_URL`, which leaves out the `https://`, so write `--base-url https://$VERCEL_URL`.

### `--verbose` flag

Shows per-file output with the pipeline stage, file path, and timing:

```
[alloy] discovering 34 pages found
[alloy] rendering content/index.md (128µs)
[alloy] rendering content/blog/first-post.md (169µs)
[alloy] Built 34 pages in 53ms
```

### `--quiet` flag

Suppresses all output except errors. Exit code communicates success or failure.

## Build output

**Interactive terminal (TTY):** A progress bar showing the current pipeline stage, percentage, and page count:

```
[alloy] Discovering... 33 pages found
[alloy] Rendering    ▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰ 100% (33/33)
[alloy] Layouts      ▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰ 100% (33/33)
[alloy] Writing      ▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰▰ 100% (33/33)
[alloy] Built 33 pages in 52ms
```

**Non-TTY (CI/CD):** Only the summary line:

```
[alloy] Built 33 pages in 52ms
```

## Build errors

An error names the file and line that failed, the page being built and the failing markup, each where it's known:

{% raw %}
```text
Error: template rendering: liquid render error in blog/hello.md: Liquid error: divided by 0
  file:   content/blog/hello.md:9
  page:   content/blog/hello.md
  markup: Views per day: {{ page.views | divided_by: 0 }}
  page.views came from content/blog/hello.md, line 3
```
{% endraw %}

In a content file, lines count from the top of the file, front matter included. `alloy build`, `alloy serve` and `alloy dev` all print these details, and `alloy dev` shows them in the browser too.

### Where a value came from

A page's data can come from front matter, a folder's `_data.yaml`, a data file or a plugin. When a template fails, the error names the source of each value on the failing line, so you know which file to fix:

{% raw %}
```text
  file:   layouts/post.liquid:2
  page:   content/blog/hello.md
  markup: <p>{{ page.words | divided_by: page.wordsPerMinute }} minute read</p>
  page.words came from content/blog/hello.md, line 3
  page.wordsPerMinute came from content/blog/_data.yaml, line 2
```
{% endraw %}

- It covers `page.…`, `site.data.…` and the variable that [pagination's `as`](/content/pagination/) names.
- Only the source that the page used is named. A value in both `_data.yaml` and front matter names the front matter.
- YAML files give the line. TOML, JSON and CSV give only the file.
- A value that a plugin set names the plugin and the hook: `page.updated was set by plugins/dates.js in onContentLoaded`. To find the hook, Alloy can run the site's data or content hooks again after the failure, up to once for each value on the line, so what they log can show several times.
- A value that isn't set anywhere, such as a field with a typo in its name, is listed too: `page.perMinute isn't set`.
- When none of the values can be traced, the error says `Alloy couldn't trace where the values on this line came from.` That's the case for a value that Alloy works out itself, such as `page.url`, and for data from [`sources`](/configuration/#sources).

### For editors and CI

Every build, and every rebuild in `alloy dev`, also writes `.alloy/build-errors.json`, so a tool doesn't have to read the terminal output:

{% raw %}
```json
{
  "version": 1,
  "errors": [
    {
      "stage": "render",
      "message": "template rendering: liquid render error in blog/hello.md: Liquid error: divided by 0",
      "file": "content/blog/hello.md",
      "line": 9,
      "page": "content/blog/hello.md",
      "markup": "Views per day: {{ page.views | divided_by: 0 }}",
      "values": [
        {
          "name": "page.views",
          "file": "content/blog/hello.md",
          "line": 3
        }
      ]
    }
  ],
  "warnings": []
}
```
{% endraw %}

`errors` is empty when there's nothing to report. A build stops at its first error, so there's usually one. A rebuild in `alloy dev` can also list a problem that doesn't stop it, such as a broken data file, which stays listed until it's fixed.

| Field | Description |
|---|---|
| `message` | The error, as in the terminal. |
| `stage` | What failed: `config`, `content` (front matter), `data` (data files), `hook` (a plugin hook), `render` (templates, filters and shortcodes) or `links` ([broken links](#broken-links), when they fail the build). |
| `hook` | The hook that failed, such as `onPagesReady`. |
| `file`, `line` | The file that failed, from the project root with forward slashes, and the line in it. For a hook, `file` is the plugin's. |
| `page` | The content file of the page being built. |
| `markup` | The line that failed. |
| `values` | [Where the values on that line came from](#where-a-value-came-from). Each has a `name`, and either `file` and `line`, `plugin` and `hook`, or `"unset": true` for a value that isn't set. |

- Only `message` is always there. The others are left out when they aren't known.
- A plugin's error is written as is, so keep keys, and replies from a service that could repeat one, out of it.
- The format is stable: `version` goes up if a change could break a tool that reads it.

`warnings` lists the [broken links](#broken-links), one entry for each link on each page:

```json
{
  "stage": "links",
  "page": "content/about.md",
  "url": "/about/",
  "link": "/team/",
  "target": "/team/",
  "draft": false
}
```

| Field | Description |
|---|---|
| `page`, `url` | The page with the link: the file to edit, and its URL. |
| `link` | The link as the page has it, such as `../team/#staff`. |
| `target` | Where it leads within the site, without the path of the `baseURL`. |
| `draft` | Whether the target is a draft. |

Other warnings aren't listed.

## Broken links

Every `alloy build` and `alloy serve` build, and every rebuild in `alloy dev`, checks the links in the finished pages. That includes links from layouts, partials, shortcodes, data and plugins. One that goes nowhere within the site, such as a link to a page that was deleted, moved or renamed, is a warning:

```text
warning: broken link to /team/, from 2 pages
  / (content/index.md): /team/
  /about/ (content/about.md): /team/
warning: broken link to /blog/spring/ (a draft), from 1 page
  /about/ (content/about.md): /blog/spring/
```

- **What's checked:** the addresses in `<a>`, `<img>`, `<source>`, `<link>` and `<script>`, `srcset` included. They can be paths, relative links, or full links that start with the site's `baseURL`. Links to other sites and to a `#section` aren't checked.
- **What a link can lead to:** everything the build writes or copies: pages, aliases, tag pages, other formats, and files such as images and stylesheets. A page's address works with and without the slash at the end, such as `/about/` and `/about`. A file's address works only without it: web servers give a 404 for `/logo.svg/`.
- **Drafts:** `alloy build` leaves them out, so a link to one is broken. `alloy dev` builds them, so there the link works.
- **Files a plugin writes by itself:** return their paths as `addOutputs` from [`onBeforeValidation`](/hooks/#onbeforevalidation), or add them to `links.ignore`.

Paths that the host serves itself, such as an API or uploaded media, go under [`links.ignore`](/configuration/#links) in the config.

To make broken links fail the build, for example in CI:

```bash
alloy build --fail-on-broken-links
```

To always do that, set `links.failOnBroken: true` in the config. It counts for `alloy build` and `alloy serve`. `alloy dev` only warns, so you can link to a page before you write it.

## Exit codes

- **Exit 0** -- command completed successfully
- **Exit 1** -- command failed (invalid config, build error, missing resource, unknown command)

## Build modes compared

| Feature | `alloy build` | `alloy serve` | `alloy dev` |
|---|---|---|---|
| Writes to `_site/` | yes | yes | yes |
| Shows drafts | no | no | yes (default) |
| File watching | no | yes (full rebuild) | yes (incremental) |
| Server | no | yes | yes |
| Use case | CI/CD, deploy | Local production preview | Active development |

Config-driven SSR is an [experimental](/experimental/ssr/) feature. When an `ssr:` block is present, `alloy build` and `alloy serve` run an extra server-side rendering phase; `alloy dev` always skips it. Plugin-based SSR via the [`onPageRendered` hook](/hooks/#onpagerendered) is separate and unaffected.

See also [Getting Started](/getting-started/) for installation and [Project Structure](/getting-started/project-structure/) for directory layout.
