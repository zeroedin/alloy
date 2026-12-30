## v0.13.0 (2026-12-30)

### Minor Changes

- `alloy build` now records the version of Alloy that built your site, in a new file next to the config file, `alloy.lock`:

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
- `alloy build`, `alloy dev` and `alloy serve` take a new option, `--base-url`, which overrides `baseURL` for one run. Use it to build one site for more than one address, such as production, staging or a branch preview, without editing the config or keeping a second one.

  With `baseURL: https://www.example.com` in `alloy.config.yaml`, a page with:

  ```liquid
  Site: {{ site.baseURL }}

  About: {{ "/about/" | absolute_url }}
  ```

  `alloy build` gives:

  ```html
  <p>Site: https://www.example.com</p>
  <p>About: https://www.example.com/about/</p>
  ```

  and `alloy build --base-url https://staging.example.com` gives:

  ```html
  <p>Site: https://staging.example.com</p>
  <p>About: https://staging.example.com/about/</p>
  ```

  The option's value is used everywhere `baseURL` is for that run: `site.baseURL`, the `url` and `absolute_url` filters, the sitemap, and the config a plugin gets in `onConfig`. The config file isn't changed.

  The value follows the same rules as `baseURL`: it must start with `http://` or `https://`, and it may include a path. An invalid value stops the command:

  ```
  Error: invalid --base-url "staging.example.com": must start with http:// or https://
  ```

  The config still needs its own `baseURL`. The option overrides it, and doesn't stand in for a missing one.
- Alloy now warns about links within the site that go nowhere, such as one to a page that was deleted, moved or renamed. Every `alloy build` and `alloy serve` build, and every rebuild in `alloy dev`, checks the links in the finished pages, so links from layouts, partials, shortcodes, data and plugins count as well as those in Markdown. The build still passes:

  ```text
  warning: broken link to /team/, from 2 pages
    / (content/index.md): /team/
    /about/ (content/about.md): /team/
  warning: broken link to /blog/spring/ (a draft), from 1 page
    /about/ (content/about.md): /blog/spring/
  ```

  - **What's checked:** the addresses in `<a>`, `<img>`, `<source>`, `<link>` and `<script>`, `srcset` included. They can be paths, relative links, or full links that start with the site's `baseURL`. Links to other sites and to a `#section` aren't checked.
  - **What counts as there:** everything the build writes or copies: pages, aliases, tag pages, other formats, and files such as images and stylesheets. For a file that a plugin writes by itself, return its path as `addOutputs` from `onBeforeValidation`, or add it to `links.ignore`. `alloy dev` now keeps the paths from `addOutputs` after a rebuild too, so a page or a file that takes one shows as a conflict there, as in `alloy build`.
  - **Drafts:** `alloy build` leaves them out, so a link to one is broken, and the warning says why. `alloy dev` builds them, so there the link works.

  If the host serves some paths itself, such as an API or uploaded media, list how they start under `links.ignore`. Paths there are within the site, without the path of a `baseURL` such as `https://example.com/docs`. To make a broken link fail `alloy build` and `alloy serve`, set `links.failOnBroken`. For a single build, such as in CI, use `alloy build --fail-on-broken-links`. `alloy dev` only ever warns.

  ```yaml
  links:
    ignore: ["/api/", "/media/"]
    failOnBroken: true
  ```

  For editors and other tools:

  - `.alloy/build-errors.json` has a `warnings` list next to `errors`, with an entry for each broken link: `{"stage": "links", "page": "content/about.md", "url": "/about/", "link": "/team/", "target": "/team/", "draft": false}`. `link` is as the page has it, and `target` is where it leads within the site. When broken links fail the build, `errors` has an entry with the stage `links` too.
  - `.alloy/page-manifest.json` gives each page `linkedFrom`, the URLs of the other pages that link to it. A page that no other page links to doesn't have it.
- A build error now names the file and line that failed, the page being built and the failing markup, under the same message as before:

  ```text
  Error: template rendering: liquid render error in blog/hello.md: Liquid error: divided by 0
    file:   content/blog/hello.md:9
    page:   content/blog/hello.md
    markup: Views per day: {{ page.views | divided_by: 0 }}
  ```

  This covers Liquid, filter and shortcode errors in layouts, partials and content, errors in the config, front matter and data files, and errors in plugin hooks. A line in a content file counts from the top of the file, front matter included. `alloy build`, `alloy serve` and `alloy dev` all print these details, each where it's known, and `alloy dev` shows them in the browser too. As before, a broken `_data.yaml` gives only a warning, which isn't listed as an error.

  For editors, CI and other tools, every build and every `alloy dev` rebuild now writes `.alloy/build-errors.json`, so they don't have to parse the terminal output:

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
        "markup": "Views per day: {{ page.views | divided_by: 0 }}"
      }
    ]
  }
  ```

  - `errors` is empty when the build passed. A build still stops at its first error. A rebuild in `alloy dev` can also list a problem that doesn't stop it, such as a broken data file, which stays listed until it's fixed.
  - `stage` is `config`, `content`, `data`, `hook` or `render`. A hook error also has `hook`, such as `onPagesReady`, and its `file` is the plugin's.
  - Paths are from the project root, with forward slashes. A field that isn't known is left out.
- `alloy dev --datetime` shows the site as it will be, or was, at a given moment, so you can check a page before its `publishDate` or after its `expiryDate`:

  ```
  $ alloy dev --datetime 2027-03-01
  Showing the site as of 2027-03-01T00:00:00Z
  Serving at http://localhost:3000
  ```

  Pages are filtered against that moment, and collections, taxonomies and pagination follow. `"now"` in templates is that moment too. It stays fixed while `alloy dev` runs. Drafts are shown as before, whatever their dates. Plugins keep the real time.

  | Format | Example |
  |---|---|
  | Date | `2027-03-01` |
  | Date and time | `"2027-03-01 09:00:00"` |
  | Date, time and offset | `2027-03-01T09:00:00-07:00` or `2027-03-01T16:00:00Z` |

  A value without an offset is read in the site's `timezone`, or UTC without one.

  **A page now expires at its `expiryDate`, not just after it.** This applies to `alloy build` and `alloy serve` too. An old page that expires at the moment its replacement publishes is no longer live with it for that one instant, so the two can share a URL.
- An object in front matter or a folder's `_data.yaml` now wins over a data file with the same name, as [the docs say](https://alloyssg.dev/content/data-cascade/#merge-rules). The two merge, and the higher level's keys win. Before, the data file won. With this `data/author.yaml`:

  ```yaml
  name: Data Author
  role: editor
  ```

  and this front matter:

  ```yaml
  author:
    name: Ana
  ```

  `{{ page.author.name }}, {{ page.author.role }}` gives `Ana, editor`. Before, it gave `Data Author, editor`.

  - **An object also replaces** a list or a single value with the same name at a lower level.
  - **`site.data` stays as it is:** `site.data.author.name` is still `Data Author`.
  - **A data file named like a setting,** such as `data/pagination.yaml`, no longer turns off `pagination` in front matter.

  **To migrate:** look for objects in front matter and `_data.yaml` that have the name of a data file. If a page should show the data file's values, read them from `site.data`, or rename one of the two. A loop over a merged object goes through its keys in alphabetical order, as it does for any object in front matter.
- A new command, `alloy schema`, prints a [JSON Schema](https://json-schema.org/) for the config file or for front matter, for the version you have installed:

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
- On a site with `languages`, pages made one per item (`perPage: 1` with a `permalink` template) now get their language's prefix, as every other page does. `pagination.first`, `last`, `previousPage` and `nextPage` get it too.

  Take this page in `content/fr/team.md`:

  ```yaml
  pagination:
    data: site.data.team
    perPage: 1
    as: member
  permalink: "/team/{{ member.slug }}/"
  ```

  | | Before | Now |
  |---|---|---|
  | `content/fr/team.md` | `/team/ana/` | `/fr/team/ana/` |

  Before, the same page in two languages stopped the build:

  ```text
  Error: output path conflicts detected (2):
    team/ana/index.html is claimed by:
      1. content/en/team.md
      2. content/fr/team.md
  ```

  The URLs of a language with `root: true` stay the same.

  **Migration:** the URLs of these pages change in every language without `root: true`, so update links to them, or add redirects. If a permalink has the prefix written in it, such as `/fr/team/{{ member.slug }}/`, remove it there. Otherwise the page gets it twice.
- A new flag, `--no-update-check`, turns off the update check for one run, whatever `updateCheck` says in the config. Use it where a request to GitHub at startup isn't wanted, or where you can't edit the site's config: hosted previews, CI, and scripts that start `alloy dev` or `alloy serve`.

  With `updateCheck: true` in `alloy.config.yaml`:

  ```
  $ alloy dev
  Serving at http://localhost:3000
  Update available: 0.11.0 → v0.12.1 — https://alloyssg.dev/upgrade/

  $ alloy dev --no-update-check
  Serving at http://localhost:3000
  ```

  With the flag, Alloy makes no request to GitHub and doesn't read or write its update cache. Every command takes the flag, so a script can pass it to any of them, but only `alloy dev` and `alloy serve` have a check for it to turn off. `alloy version --check` still checks, and the config is still the only way to turn the check on.
- A site whose only language has `root: true` now builds that language at the site's root, as a site with several languages does. With this config, and pages in `content/en/`:

  ```yaml
  languages:
    en:
      root: true
  ```

  | | Before | Now |
  |---|---|---|
  | `content/en/index.md` | `/en/`, and no home page at `/` | `/` |
  | `content/en/about.md` | `/en/about/` | `/about/` |
  | `page.lang` and `site.language.code` | empty | `en` |
  | `site.language.strings` | empty | the strings from the config |
  | `collections.blog`, for `content/en/blog/` | empty | its posts |

  So you can add a second language later without moving a page.

  **Migration:** the site's URLs change as shown. To keep the old ones, remove `languages` from the config: the site was built as if it wasn't there. Otherwise, move what's outside `content/en/` into it, since only that folder is built now.

  Nothing changes for a site that has its pages in `content/` itself, with no `content/en/` folder, or for a language without `root: true`.
- Every build, and every rebuild in `alloy dev`, now writes `.alloy/page-manifest.json`. It lists each page the build made, with its URL and the file to edit to change it. An editor or other tool can read it to open a page's source from its URL, or find a page's URL from its file, without repeating Alloy's permalink rules.

  For a site with a post that has an alias and a JSON output, a `tags` taxonomy, and a team page paginated into two pages (one page per line here):

  ```json
  {
    "version": 1,
    "pages": [
      {"url": "/post/", "source": "content/post.md", "aliases": ["/old/"], "outputs": ["/post/index.json"]},
      {"url": "/tags/", "source": "layouts/tags.liquid"},
      {"url": "/tags/news/", "source": "layouts/tags.liquid"},
      {"url": "/team/", "source": "content/team.md"},
      {"url": "/team/page/2/", "source": "content/team.md"}
    ]
  }
  ```

  - `source` is always a file, from the project root with forward slashes: the content file, for each page pagination makes from it too; the layout that renders a taxonomy's pages; or the plugin file for a page a plugin adds in `onPagesReady`.
  - `aliases` and `outputs` appear only when a page has them. On a multilingual site, each page also has `lang`, except a page a plugin adds without `lang` in its front matter.
  - Pages are sorted by URL, so the same site gives the same file. A page with `permalink: false` isn't listed. Drafts are listed in `alloy dev`, which builds them, and not in `alloy build`.
  - A failed build leaves the last good file in place, and the file is never copied to the output.

  There's no option to set: the file is written every time.
- A `permalink` that is an address on another site now stops the build. A page is part of your site, so its `permalink` has to be a path:

  ```
  Error: permalink resolution: a.md: permalink "https://example.com/a/" must be a path, such as "/about/": "https:" at its start makes it an address on another site
    file:   content/a.md
    page:   content/a.md
  ```

  Before, Alloy wrote that page to `_site/https:/example.com/a/`, with a broken address in `sitemap.xml`. This goes for a `permalink` in front matter or `_data.yaml`, with a template or without, and for each page that pagination makes.

  **To migrate:** if a build stops with this error, change the `permalink` to a path, or use `permalink: false` for a page that shouldn't be written.

  A `permalink` that starts with `//` stops the build too, since browsers read `//about/` as a site called `about`. You can get one from a pattern with an empty part: with `permalink: "/:section/:slug/"` in `content/_data.yaml`, `content/about.md` isn't in a section, so it gets `//about/`. Give that page a `permalink` of its own, or move the pattern into the `_data.yaml` of each section.
- A filter that Alloy doesn't know now fails the build in a partial used with `{% render %}` too, as it already did in layouts, in content, and in partials used with `{% include %}`. Before, the build passed, and the page showed the value without the filter.

  `layouts/partials/card.liquid`, with a typo in `upcase`:

  ```liquid
  <h2>{{ title | upcse }}</h2>
  ```

  A layout with `{% render "partials/card", title: page.title %}` used to print `<h2>Hello</h2>`. Now the build stops:

  ```text
  Error: rendering layout /site/layouts/default.liquid: liquid render error in /site/layouts/default.liquid: Liquid error: undefined filter upcse
    file:   layouts/partials/card.liquid:1
    page:   content/index.md
    markup: <h2>{{ title | upcse }}</h2>
  ```

  Every other filter error in a rendered partial, such as a division by zero, now names the line in the partial too, not only the file.

  **Migration:** a build that passed with an unknown filter in a rendered partial now fails. Correct the filter's name, or remove the filter if the page is right without it. If the filter comes from a plugin, check that the plugin is in the `plugins` folder and that it registers the filter under that name.
- A new top-level config key, `timezone`, sets the site's time zone, with an IANA name such as `America/Los_Angeles`. Nothing changes for a site that doesn't set it: a date with an offset keeps that offset, a date without one is UTC, and an unquoted TOML date without one and `"now"` use the offset that the build machine has at the time of the build.

  ```yaml
  timezone: America/Los_Angeles
  ```

  With it, a date written without an offset, such as `2026-05-01` or `2026-05-01 09:00:00`, means that time in the site's zone. That holds for front matter (YAML, TOML or JSON, built-in and custom fields), data files in `data/` and `_data.yaml`, and a date string given to the `date` filter. A date with an offset, such as `2026-05-02T05:00:00Z`, keeps its exact moment. Every date is shown in the site's zone: the `date` filter, `"now"`, and the `:year`, `:month` and `:day` permalink tokens.

  A page with `date: 2026-05-01` and `{{ page.date | date: "%B %-d, %Y %H:%M %Z" }}`:

  | | Without `timezone` | With `timezone: America/Los_Angeles` |
  |---|---|---|
  | `date: 2026-05-01` | May 1, 2026 00:00 UTC | May 1, 2026 00:00 PDT |
  | `date: 2026-05-02T05:00:00Z` | May 2, 2026 05:00 UTC | May 1, 2026 22:00 PDT |

  If you add `timezone` to an existing site, its dates without an offset move from UTC to your zone. An unquoted TOML date moves from the build machine's offset instead. A `publishDate` or `expiryDate` then takes effect at that time in your zone, and a date near midnight can move to another day, in the page and in a URL built from `:year`, `:month` and `:day`.

  An unknown zone stops the build:

  ```
  Error: validation error: timezone: unknown time zone "America/Las_Angeles"
  ```

  Alloy now carries its own time zone database, so a zone works on a machine without one.
- A `rest` or `graphql` source that fails to fetch now fails the build, as a `plugin` source already did. Before, the build printed a warning and went on, and pages that read the source rendered with nothing there.

  ```text
  Error: source "weather": fetch HTTP 503 from http://localhost:4000/weather.json
  ```

  A GraphQL response with an `errors` array fails the build too, even when it also has some of the data. The error includes the server's messages. Before, Alloy used whatever data came back, without a warning. A failed response is never cached, so the next build fetches the source again.

  A source whose `type` isn't `rest`, `graphql` or `plugin`, such as a typo, also fails the build. Before, it printed a warning and was skipped:

  ```text
  Error: source "weather": unknown type "rset": use rest, graphql or plugin
  ```

  **Migration:** a build that passed with a failing source, or one with an unknown `type`, now fails. The error names the source to fix. While a source is down:

  - `alloy serve` doesn't start. A running `alloy serve` fetches its sources again on each rebuild, so it exits with status 1 the next time you change a content, layout, data, component or plugin file. Start it again once the source is back. A source with `cache` isn't fetched again until its saved copy is too old, so it doesn't stop the server before then.
  - `alloy dev` starts, but shows the error instead of the site. Once the source is back, the next file change builds the site.

  If your site should still build without the data, fetch it in a [plugin source](https://alloyssg.dev/plugins/node/#data-source-plugins) that catches the error:

  ```javascript
  // plugins/weather.js
  export const runtime = "node";

  export default function(alloy) {
    alloy.source("weather", async () => {
      try {
        const response = await fetch("http://localhost:4000/weather.json", {
          signal: AbortSignal.timeout(3000),
        });
        if (!response.ok) throw new Error(`HTTP ${response.status}`);
        return await response.json();
      } catch (err) {
        console.warn(`weather: ${err.message}, building without it`);
        return {};
      }
    });
  }
  ```

  ```yaml
  sources:
    weather:
      type: plugin
      plugin: weather
  ```
- `rest` and `graphql` sources can send request headers, with secret values read from environment variables. An API that needs only a key in a header no longer takes a Node plugin.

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
  WEATHER_KEY=abc123-demo-key alloy build
  ```

  - `${NAME}` in a header's value is replaced with that environment variable. Write `$${` for a literal `${`. Alloy doesn't read a `.env` file.
  - A variable that isn't set, or is empty, stops `alloy build` and `alloy serve` before any request is sent. `alloy dev` prints a warning instead and leaves that source's data empty, so you can work on the rest of the site:

    ```text
    Error: source "weather": header "Authorization" needs the environment variable WEATHER_KEY, which isn't set or is empty
    ```

  - A header with a variable is only sent over `https://`, or to `localhost`. A redirect to another host drops all of the source's headers.
  - Errors, warnings, `--verbose` output and the fetch cache never show the value. The one exception is a value shorter than 8 characters that the service repeats in its own error message. A reply that has the value isn't cached. Plugins see `${WEATHER_KEY}` in the config, not the value.
  - After you change a key, a source with `cache` still uses its saved copy until that's too old. Run `alloy build --refetch` to fetch with the new key now.
  - After each build and rebuild, Alloy looks for the values in every file of the output, in case a service sends a key back and a page prints it. If it finds one of 8 characters or more, the build fails:

    ```text
    Error: the output has the value of the environment variable WEATHER_KEY, which a source sends in its headers, in index.html
    ```

    A key that has to be in the page, such as a browser key for a map, doesn't belong in `headers`. Put it in a data file or in front matter.

    The check can't tell a key from an ordinary word. Write a value that isn't secret, such as `production`, straight in the config instead of in a variable.

  **Upgrading:** you don't need to do anything, except in two cases:

  - A `headers` block that's already on a `rest` or `graphql` source did nothing before. It's sent now, so remove it if the service shouldn't get it.
  - A `rest` request can now take at most 30 seconds, as a `graphql` one already could. A slower one fails the build.
- A page's URL can no longer lead outside the output directory. A `permalink` or an alias that goes above the site's root now stops the build, before anything is deleted or written. With `permalink: /../out/` in `content/a.md`:

  ```text
  Error: permalink resolution: a.md: permalink "/../out/" writes outside the output directory
    file:   content/a.md
    page:   content/a.md
  ```

  Before, the build passed and wrote that page to `out/index.html`, next to `_site`. An alias such as `/../plugins/new.js` could replace a file of your own project.

  This goes for every way to get a URL: `permalink` in front matter or `_data.yaml`, with a template or without, a `slug`, `aliases`, a page that a plugin adds, `pagination.path`, a taxonomy's name or `permalink`, and a language's code. `alloy dev` shows the error in the browser and keeps running.

  A URL with `.` or `..` in it that stays inside is now cleaned up. With `permalink: /x/../about/`:

  | | Before | Now |
  |---|---|---|
  | Written to | `_site/about/index.html` | `_site/about/index.html` |
  | `page.url` | `/x/../about/` | `/about/` |
  | `sitemap.xml` | `https://example.com/x/../about/` | `https://example.com/about/` |

  So links to `/about/` work with `--fail-on-broken-links`, and another page at `/about/` is reported as a conflict.

  **To migrate:** if a build stops with this error, change the URL to a path inside the site. To put files somewhere else, copy them from `_site` after the build. On a site with `languages`, a `permalink` can't leave its language's folder either: `/../about/` in `content/fr/` used to give `/about/`, and is now an error.
- When a template fails on a line that uses your site's data, the build error now also names where each value on that line came from, so you don't have to search front matter, `_data.yaml` and data files for the one to fix:

  ```text
    file:   layouts/post.liquid:2
    page:   content/blog/hello.md
    markup: <p>{{ page.words | divided_by: page.wordsPerMinute }} minute read</p>
    page.words came from content/blog/hello.md, line 3
    page.wordsPerMinute came from content/blog/_data.yaml, line 2
  ```

  - It covers `page.…`, `site.data.…` and the variable that pagination's `as` names. Only the source the page used is named: a value in both `_data.yaml` and front matter names the front matter. An object that several files add to names each of them.
  - YAML files give the line. TOML, JSON and CSV give only the file.
  - For a value a plugin sets, the error names the plugin and the hook: `page.updated was set by plugins/dates.js in onContentLoaded`.
  - A value that isn't set anywhere, such as a field with a typo in its name, is listed too: `page.perMinute isn't set`.
  - When none of the values can be traced, the error says `Alloy couldn't trace where the values on this line came from.` That's the case for a value Alloy works out itself, such as `page.url`, for data from `sources`, and for a hook that gives another result each time it runs.

  The lines show in the terminal and in the browser with `alloy dev`. In `.alloy/build-errors.json`, the error has a new `values` list:

  ```json
  "values": [
    {"name": "page.words", "file": "content/blog/hello.md", "line": 3},
    {"name": "page.wordsPerMinute", "file": "content/blog/_data.yaml", "line": 2}
  ]
  ```

  A value a plugin sets has `plugin` and `hook` in place of `file` and `line`, and one that isn't set has `"unset": true`. To find that hook, Alloy can run the site's data or content hooks again after the failure, up to once for each value on the line, so what they log can show several times. A build that passes isn't affected.

### Patch Changes

- An absolute `build.output` or `--output` inside the project now works as the relative one does:

  ```yaml
  build:
    output: /home/me/site/public
  ```

  - **`alloy dev` and `alloy serve` serve the pages.** Before, every address was a 404, and changed files were copied to a second folder with the whole path in it.
  - **A build no longer deletes your source files.** Alloy refuses an output folder such as `content`, since a build empties it first. It didn't when the output folder or `structure.content` was written another way, such as with the full path or `../site/content`, and the files in there were deleted. For example, `alloy build --output "$PWD/content"` now stops too: `output directory "content" conflicts with managed directory "content"`. The same goes for the other `structure` folders.
  - **A plugin's `onBuildComplete` hook gets the relative path.** `outputDir` is now `public` here, not `/home/me/site/public`. If a Node plugin needs the full path, `path.resolve(outputDir)` gives it.
- In `onBeforeValidation`, a plugin can now write a path in `addOutputs` as `feed.json`, `./feed.json` or `/feed.json`: all three mean the same file. Before, Alloy took them for three different files:

  - **A conflict was missed.** With a file `static/feed.json`, a plugin that added `./feed.json` or `/feed.json` passed the build, and one file could replace the other. The build now stops, as it does for `feed.json`.
  - **A good link was reported as broken.** With `./feed.json`, a link to `/feed.json` gave a warning, and `links.failOnBroken` stopped the build.

  `onAfterValidation` gets the path as `feed.json` in its `outputPaths` too.
- `alloy dev` now runs `onAfterValidation` again after a data file changes, as a full build does. Before, what the hook had added to `site.data` was gone until the next full rebuild. With this plugin:

  ```js
  export default function (alloy) {
    alloy.hook("onAfterValidation", {}, ({ cascade }) => ({
      cascade: { stamp: { v: "S " + cascade.team.name } },
    }));
  }
  ```

  `{{ site.data.stamp.v }}` is `S one` when `data/team.yaml` has `name: one`, and `S two` on the next page built after you change it to `name: two`. Before, it was empty then.

  - **Only templates get the hook's changes in `alloy dev` now,** as in a full build. Before, `page` values, pagination and `alloy.data` got them too, until a data file changed. So an item that the hook added to a paginated list got a page in `alloy dev` that `alloy build` didn't make.
  - **If you delete the data folder,** `onDataFetched` and `onAfterValidation` run on the data that's left.
- Alloy now warns about a relative link that works on a page but goes nowhere from one of its aliases. An alias has the same HTML at another address, so with `aliases: ["/who/is/this/"]`, the image `![me](me.png)` shows on `/about/` but is missing on the alias:

  ```text
  warning: broken link to /who/is/this/me.png, from 1 page
    /who/is/this/ (content/about/index.md): me.png
  ```

  To fix it, start the link from the root of the site: `![me](/about/me.png)`. A link that leads to the same missing address from both, such as `/gone/`, still counts once, for the page. With `links.failOnBroken` or `--fail-on-broken-links`, a link that only breaks on an alias now fails the build too.
- In `alloy dev`, a page comes back to its address once a conflict over it is fixed. For example, with `content/a.md` and `content/b.md`:

  1. Add `permalink: /b/` to `a.md`. The browser shows the conflict, and `/b/` has page A.
  2. Take the permalink out again. `/b/` has page B.

  Before, `/b/` kept page A until you edited `b.md` or restarted `alloy dev`. The same goes for an alias, and for a page that you delete to fix the conflict. The broken links on page B are listed again too.
- In `alloy dev`, a copied file now comes back once a page no longer uses its address. Say a site has `static/feed.xml`, and you give a page this front matter:

  ```yaml
  permalink: /feed.xml
  ```

  `alloy dev` reports the conflict, and `/feed.xml` shows the page. Before, it went on showing the page after you removed the `permalink` or deleted the page, until a restart. Now it's the file again. The same goes for a file in `assets/`, a `passthrough` file and a file next to your pages in `content/`.
- `{{ page.slug }}` now ignores a `slug` set in a `_data.yaml`, and gives the page's own slug: its front matter `slug`, else its title, else its file name. Before, a folder's `slug` showed on every page in it, though their URLs never used it, so a link built from `page.slug` could point at a page that doesn't exist.

  For example, with this `content/blog/_data.yaml`, and a `content/blog/post.md` titled "Post":

  ```yaml
  slug: foo
  permalink: "/blog/:slug/"
  ```

  The page builds to `/blog/post/`, as before. `{{ page.slug }}` on it was `foo`, and is now `post`.

  The build also warns about each `_data.yaml` that sets `slug`:

  ```text
  warning: slug in content/blog/_data.yaml has no effect: a page's slug comes from its own front matter, its title or its file name
  ```

  URLs don't change. If you see the warning, remove `slug` from that file. If a template read the folder's value from `page.slug`, give it another name, such as `section_slug`, and read `{{ page.section_slug }}` instead.
- When a data file breaks while `alloy dev` runs, the browser now shows the error, with the file and the line. Before, only the terminal had a warning, the rebuild reported `rebuild complete`, and the browser showed nothing.

  The pages still show the last good data, as before. The error stays until the data loads again, because the file is fixed or deleted, whatever else you edit in the meantime. It's in `.alloy/build-errors.json` too:

  ```json
  {
    "version": 1,
    "errors": [
      {
        "stage": "data",
        "message": "data directory /site/data: parsing YAML /site/data/team.yaml: yaml: line 1: did not find expected ',' or ']'",
        "file": "data/team.yaml",
        "line": 2,
        "markup": "role: [editor"
      }
    ]
  }
  ```

  The same goes for other errors in the data files, such as two files with the same name and different extensions.
- `alloy dev` now shows a change to a file next to your pages in `content/`, such as an image, a stylesheet or a whole HTML document. Before, after an edit to `content/blog/chart.svg`, the terminal said `rebuild complete`, but `/blog/chart.svg` stayed as it was until a restart. A new file gave a 404, and a deleted one was still there.
- In `alloy dev`, pages that get their `pagination` from a `_data.yaml` now show every edit to their data file. Before, they showed only the first edit after a start.

  For example, `content/shop/_data.yaml` makes a page of each product, and `content/shop/product.md` prints its price:

  ```yaml
  pagination:
    data: site.data.products
    perPage: 1
    as: product
  permalink: "/shop/{{ product.slug }}/"
  ```

  After you changed a price in `data/products.yaml` from 8 to 9, and then to 10, `/shop/mug/` still showed 9. Now it shows 10.
- After an edit on a multi-language site, `alloy dev` now writes each page where `alloy build` does. Before, a rebuild ignored the languages. With `en` as the root language, `fr`, and `permalink: "/news/:slug/"` in each language's `blog/_data.yaml`:

  | Edited page | Before, written to | Now, written to |
  |---|---|---|
  | `content/en/about.md` | `/en/about/`, and `/about/` kept the old text | `/about/` |
  | `content/fr/blog/post.md` | `/news/post/`, over the English post | `/fr/news/post/` |

  `page.lang` was also empty on every page that a rebuild rendered.

  As with one language, an edit renders only the pages that need it. A page's translations are rendered with it when its front matter or its folder's `_data.yaml` changes, and when you add or delete it, because they can show its title and link to it. After a change to its text only, they aren't.
- When a page moves or is deleted, `alloy dev` now deletes its files at the old address. Say you change a page's permalink while `alloy dev` runs:

  ```yaml
  permalink: /first/
  aliases: [/old/]
  ```

  to

  ```yaml
  permalink: /moved/
  ```

  Now `/first/` and `/old/` show the 404 page, as they will on the site you publish. Before, both went on showing the old page until a restart. The same goes for a page's other formats, such as `/first/index.json`.

  A file stays when something else uses its address now, such as another page or a file in `static/`.
- In `alloy dev`, an edit to the layout of your tag pages, or any other taxonomy's, now shows on those pages. Before, they kept the old layout until you restarted or edited a page's front matter, and every other page was rendered instead. A partial that the layout includes had the same problem.

  Only the taxonomy's pages are rendered after an edit to its layout, unless other pages use that layout too.
- A language with no settings no longer crashes the build. `fr:` with nothing after it now means the same as `fr: {}`:

  ```yaml
  languages:
    en:
      root: true
    fr:
  ```

  The French pages are built under `/fr/`, with the site's title.
- A source with nothing after its name no longer crashes Alloy:

  ```yaml
  sources:
    posts:
  ```

  `alloy build` and `alloy serve` now stop with an error that says what's missing, as they do for `posts: {}`, and `alloy dev` shows it:

  ```
  Error: source "posts": unknown type "": use rest, graphql or plugin
  ```

  Before, all three stopped with `panic: runtime error: invalid memory address or nil pointer dereference`.
- Alloy built with Go 1.27, such as with `go install`, no longer prints two warnings before every command:

  ```
  WARNING: sonic/decoder only supports (go1.17~1.26 and amd64 CPU) or (go1.20~1.26 and arm64 CPU), but your environment is not suitable and will fallback to encoding/json
  WARNING: sonic/ast only supports (go1.17~1.26 and amd64 CPU) or (go1.20~1.26 and arm64 CPU), but your environment is not suitable and will fallback to encoding/json
  ```

  The downloads from GitHub and Homebrew weren't affected.
- `go install` works again:

  ```sh
  go install github.com/zeroedin/alloy@latest
  ```

  Before, it stopped with an error, and no `alloy` was installed:

  ```
  The go.mod file for the module providing named packages contains one or
  more replace directives. It must not contain directives that would cause
  it to be interpreted differently than if it were the main module.
  ```

  Alloy's Liquid library is also updated, to liquidgo v5.14.8. This fixes `{% when %}` with three or more values: when the second one was in quotes, the ones after it were ignored. For a page with `kind: help`, this printed `other` and now prints `book`:

  ```liquid
  {% case page.kind %}
    {% when "docs", "guide", "help" %}book
    {% else %}other
  {% endcase %}
  ```

  If a template has a second `{% when %}` for a value that was ignored, such as `{% when "help" %}` here, both now match and both are printed. Keep that value only in the `{% when %}` that should print, and take it out of the other.
- With `perPage: 1`, a `permalink` can now come from the item alone. Before, this stopped the build:

  ```yaml
  pagination:
    data: site.data.products
    perPage: 1
    as: product
  permalink: "{{ product.url }}"
  ```

  Products with the URLs `/shoes/` and `/hats/red/` now get their pages at `/shoes/` and `/hats/red/`. A product without one stops the build:

  ```
  Error: pagination for products.md: item 3: template permalink "{{ product.url }}" rendered to empty string for products.md
    file:   content/products.md
    page:   content/products.md
  ```

  - **A plugin's filter** in such a `permalink` now only gets the items' values. Before, it also got an empty one, which could stop the build.
  - **The source page,** `products.md` here, has no URL of its own anymore: `url` is empty where a collection or a tag lists it. Before, it was one that didn't exist, such as `/shop//` for `/shop/{{ product.slug }}/`.
- On a site with `languages`, a file next to a page, such as an image, no longer stops the build. Before, Alloy looked for `content/en/blog/pic.png` in `content/blog/`:

  ```text
  Error: copying content passthrough blog/pic.png: stat /site/content/blog/pic.png: no such file or directory
  ```

  Each file now goes where its language's pages go. With `en` as the root language:

  | File | Copied to |
  |---|---|
  | `content/en/blog/pic.png` | `/blog/pic.png` |
  | `content/fr/blog/pic.png` | `/fr/blog/pic.png` |

  As with pages, when each language has its own folder, only files in those folders count. A file in `content/` itself isn't copied.
- Languages with the same `weight`, or none, now come in the same order in every build: the order of their codes. Before, the order was random, so a list of `page.translations` could change from one build to the next:

  ```yaml
  languages:
    en:
    fr:
    de:
    es:
  ```

  ```liquid
  {% for t in page.translations %}{{ t.lang }} {% endfor %}
  ```

  On an English page, this now always gives `de es fr`. Before, it gave `fr de es`, `es fr de` or `de es fr`.

  A different `weight` still comes first. If one of these languages has to be the default, give it the lowest `weight`.
- Alloy now warns about a link to a file with a slash at the end, such as `/logo.svg/`. A web server gives 404 for that address, although `/logo.svg` works:

  ```text
  warning: broken link to /logo.svg/, from 1 page
    / (content/index.md): /logo.svg/
  ```

  A link to a page's folder still works with and without the slash, such as `/about/` and `/about`. With `links.failOnBroken` or `--fail-on-broken-links`, a link like `/logo.svg/` now fails the build too.
- Live reload in `alloy dev` now works when you open the site over HTTPS, such as through a reverse proxy, a tunnel or a hosted development environment. Before, the page loaded but never refreshed after a rebuild, and the browser logged:

  ```
  Mixed Content: The page at 'https://alloy.test:8443/' was loaded over HTTPS, but attempted to connect to the insecure WebSocket endpoint 'ws://alloy.test:8443/_alloy/ws'. This request has been blocked; this endpoint must be available over WSS.
  ```

  `alloy dev` still serves plain HTTP. Your proxy needs to pass WebSocket connections to `/_alloy/ws` through to it. On `http://localhost`, nothing changes.
- `alloy dev` and `alloy serve` now follow whole folders in `static/`, `assets/` and `passthrough` folders, so the site has the files that a build would give it:

  - **A folder copied or moved in:** its files are copied, those in its subfolders too, and later edits to them are picked up. Before, none of them were, and the site got an empty file with the folder's name.
  - **A folder renamed, moved out or deleted:** the files it had are removed from the site. Before, renaming or moving one left them there.
  - **A file that conflicts with another output:** `alloy dev` reports it, leaves it out and copies the rest of the folder. `alloy serve` stops with the error, as it does for any conflict.
  - **A folder that `exclude` names** is left out with everything in it when `from` is a folder. Before, a file in one was copied to the site when you edited it. When `from` is a glob, such as `shared/**/*`, `exclude` is still compared with each file, as in a build: write `private/**` to leave out what's in `private`.

  `alloy dev` also no longer prints a warning for a file that `exclude` leaves out of a `passthrough` folder.

  In `alloy dev`, an `onFileChanged` hook now gets an event for each file in such a folder, and none for the folder itself.
- When a template fails on a line that uses `page.slug`, the build error now also names the plugin that set the slug when the slug is a number:

  ```text
    file:   layouts/default.liquid:1
    page:   content/post.md
    markup: <body id="{{ page.slug | divided_by: 0 }}">{{ content }}</body>
    page.slug was set by plugins/ids.js in onContentLoaded
  ```

  It used to say `Alloy couldn't trace where the values on this line came from.`, although it named the plugin for a slug that is text.
- An `onConfig` hook now starts from the site's own config on every rebuild in `alloy serve` and `alloy dev`. Before, it got the config it had already changed, so its changes added up. A plugin that adds a passthrough added it twice:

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
- `{{ page.slug }}` now gives the page's slug wherever it's read: in a template permalink, in a layout and in a list of pages. It's the same value as the `:slug` token: the front matter `slug`, else the slugified title, else the file name. Before, it was empty unless the page set `slug:` in its front matter.

  `content/my-post.md`:

  ```yaml
  ---
  title: My Post
  layout: default
  date: 2026-04-10
  permalink: "/blog/{{ page.date | date: '%Y/%m' }}/{{ page.slug }}/"
  ---
  ```

  Before, this page built to `/blog/2026/04/`. Now it builds to `/blog/2026/04/my-post/`.

  If a template permalink uses `{{ page.slug }}` on pages without `slug:`, their URLs change to include the slug. A layout that checks `{% if page.slug %}` now always sees a value.

  A number `slug`, such as `slug: 2024`, now counts as its text everywhere, including the `:slug` token, which used to skip it and use the title. With `permalink: "/blog/:year/:slug/"` in `content/blog/_data.yaml`:

  ```yaml
  ---
  title: Hello There
  slug: 2024
  date: 2026-01-02
  ---
  ```

  Before, this page built to `/blog/2026/hello-there/`. Now it builds to `/blog/2026/2024/`. If you set a number `slug` on pages under a `:slug` pattern, their URLs change to use it.
- `outputs` and `aliases` now work on a page with `pagination`. Before, they did nothing there, with no warning. For a list of three team members, two to a page:

  ```yaml
  # content/list.md front matter
  pagination:
    data: site.data.team
    perPage: 2
    as: members
  outputs: ["html", "json"]
  aliases: ["/old-list/"]
  ```

  Alloy now writes:

  ```
  _site/list/index.html
  _site/list/index.json
  _site/list/page/2/index.html
  _site/list/page/2/index.json
  _site/old-list/index.html
  ```

  - **`outputs`:** every page has every format.
  - **`aliases`:** an alias is one URL, so it gets a copy of the first page only.

  If one of your paginated pages already has these settings, its next build can fail where it passed before, as it does for any other page: when a format has no layout, such as `default.json.liquid`, or when another page already has the alias as its URL.
- On a site with `languages`, `page.translations` on a paginated page now matches pages by their number: page 2 with page 2. Before, each page listed the other pages of its own language, and every page of the other languages.

  For `content/en/news.md` and `content/fr/news.md`, with three pages each, `/news/page/2/` lists:

  | Before | Now |
  |---|---|
  | `/news/`, `/news/page/3/`, `/fr/news/`, `/fr/news/page/2/`, `/fr/news/page/3/` | `/fr/news/page/2/` |

  - A language that has no page with that number is left out.
  - A page without pagination counts as page 1.
  - Pages made one per item (`perPage: 1` with a `permalink` template) are matched by number as well, so keep the items in the same order in each language.
- `alloy dev` and `alloy serve` now update a file for every `passthrough` entry that copies it, as a build does. Before, only the first entry whose `from` has the file counted, even when that entry's `exclude` leaves the file out:

  ```yaml
  passthrough:
    - from: vendor
      to: lib
      exclude: ["fonts/**"]
    - from: vendor/fonts
      to: fonts
  ```

  An edit to `vendor/fonts/brand.woff2` didn't reach `/fonts/brand.woff2` until the next build, and after you deleted the file, its copy stayed. The same went for the second copy when two entries copy one folder to two places.
- `alloy dev` and `alloy serve` now update a changed `passthrough` file whatever way `from` is written:

  ```yaml
  passthrough:
    - from: ../design-system/dist
      to: elements
    - from: ./vendor/
      to: lib
    - from: robots.txt
      to: robots.txt
  ```

  In `alloy dev`, a file in a folder outside the project, or in one written with `./` or a last `/`, stayed as it was in the output until a restart. In both, so did a single file such as `robots.txt`.

  `alloy dev` now also updates:

  - a file that's in both a `watch` entry and a `passthrough` entry,
  - a file that an entry for a folder above `static/`, `assets/` or `content/` copies too, such as `from: .`,
  - a file in `static/` or `assets/` when `structure` has that folder as `./public` or `../public`.

  With `from: .` or a pattern such as `*.txt`, neither server rebuilds the site over and over anymore.
- A `passthrough` entry that copies the site into itself now fails before anything is written, with an error that names the entry. Before, the copy went on copying its own copy until the path was too long, and left hundreds of nested folders in `_site`.

  - **An entry without `from`,** such as one with a typo in the key:

    ```text
    Error: validation error: passthrough[1].from: missing
    ```

  - **A `from` folder that has the output folder in it,** such as `"."`:

    ```text
    Error: validation error: passthrough[0].from: "." contains the output directory
    ```

  To copy such a folder, leave the output folder out:

  ```yaml
  passthrough:
    - from: "."
      to: source
      exclude: ["_site/"]
  ```
- `alloy dev` and `alloy serve` now say `Serving at` once they watch your files, so every change after that line shows. Before, the line came a little too early, and a change right after it could be missed: the browser kept the old page until you saved the file again. In `alloy dev`, a slow `onDevServerStart` hook could make that gap last seconds.
- On a multi-language site, `site.pages` is now the same list in every language: the content pages of every language, and no taxonomy pages, as on a single-language site. Before, the pages of a later language also listed the taxonomy pages of the languages before it.

  With `en` as the root language, then `fr`, a `tags` taxonomy, one post tagged `news` in each language, and this layout:

  ```liquid
  {% for p in site.pages %}{{ p.url }} {% endfor %}
  ```

  | Page | Before | Now |
  |---|---|---|
  | `/post/` | `/post/ /fr/post/` | `/post/ /fr/post/` |
  | `/fr/post/` | `/post/ /fr/post/ /tags/ /tags/news/` | `/post/ /fr/post/` |

  If a layout links to tag pages it finds in `site.pages`, build the links from `taxonomies.tags` instead. It has the tags of the page's own language, each with its content pages:

  ```liquid
  {% for tag in taxonomies.tags %}
  <a href="{% if site.language.code != "en" %}/{{ site.language.code }}{% endif %}/tags/{{ tag[0] | slugify }}/">{{ tag[0] }}</a>
  {% endfor %}
  ```

  On `/fr/post/`, this gives `<a href="/fr/tags/news/">news</a>`. It fits a taxonomy without its own `permalink`, and tags with only plain letters, digits, spaces and hyphens. For other tags, such as `Node.js`, `slugify` can give a different address than the tag page has.
- `sitemap.xml` now has the address of each page, and only of pages that exist:

  - **A page that is a file has no slash after it.** `permalink: /contact.html` was listed as `https://example.com/contact.html/`.
  - **A `permalink` without a slash at its start works.** `permalink: about/` was listed as `https://example.comabout/`. It now means `/about/` everywhere, `page.url` included, so a link to it works from every page. If a template adds the missing slash itself, as in `/{{ page.url }}`, take that slash out.
  - **A page with `permalink: false` isn't listed.** It was listed as the homepage, `https://example.com/`, even on a site without one.
- `sitemap: false` and `sitemap: true` now also work in a TOML or JSON config. Before, they stopped the build:

  ```text
  Error: loading config: parsing config TOML: toml: line 3 (last key "sitemap"): type mismatch for config.SitemapConfig: expected table but found bool
  ```

  To build a site without `sitemap.xml`, set this in `alloy.config.toml`:

  ```toml
  sitemap = false
  ```

  or this in `alloy.config.json`:

  ```json
  { "sitemap": false }
  ```
- A whole number as a page's sitemap priority now counts. With this front matter, the page's entry in `sitemap.xml` has `<priority>1.0</priority>`, as with `priority: 1.0`:

  ```yaml
  sitemap:
    priority: 1
  ```

  Before, the number was ignored in YAML and TOML, and the page got the `sitemap.priority` from the config, or none. It works in a folder's `_data.yaml` too.
- `cache` now works for `rest` and `graphql` sources. A source with `cache: N` is fetched once, then read from `.alloy/fetch-cache/` until the saved copy is N seconds old. Before, these sources were fetched on every build, whatever `cache` said, and `graphql` sources were never cached.

  ```yaml
  sources:
    weather:
      type: rest
      url: http://127.0.0.1:8765/weather.json
      cache: 3600
  ```

  With this config, two `alloy build` runs in a row make one request to the URL; the second build uses the saved copy.

  - A source without `cache` is still fetched on every build.
  - Changing a source's URL, endpoint or query fetches it fresh, so a saved copy is never served for a different address or query.
  - `alloy build` now takes `--refetch`, as `alloy dev` and `alloy serve` do: it skips the saved copies, fetches every source and saves the results.
  - If a copy can't be saved, the build goes on, with a warning naming the source.

  **Upgrading:** if your site already sets `cache` on a `rest` or `graphql` source, builds now use the saved copy, so a change to the remote data shows up only once the copy is older than `cache` seconds. Run `alloy build --refetch` to get the latest data now. Copies saved by earlier versions aren't used, so the first build after upgrading fetches each source once.
- In `alloy dev`, an output path conflict now leaves the browser's error overlay as soon as it's resolved. Before, after you added a `static/` file that goes to another file's path and then deleted it, the error stayed until you edited a page.

  - **The other file is deleted:** the file that was held back is now copied. Before, it stayed out of the site.
  - **More than one conflict:** the overlay lists them all, and only the resolved one goes away. Before, a new conflict could hide an earlier one.
- `alloy dev` now warns right away when an `onDevServerStart` hook runs past its time limit (`plugins.timeout`, 5 seconds by default), both at startup and when it loads an edited plugin again:

  ```text
  warning: plugins/h.js: onDevServerStart ran past its limit of 5000ms (plugins.timeout); alloy dev waits until it ends
  ```

  With a JavaScript plugin, `alloy dev` can't go on before the hook ends, so a hook that never ends used to stop it without a word. With a `.wasm` plugin it goes on, and the warning leaves out the last part.

  Before, a slow hook gave a warning only with the next rebuild, again with each one after that, and without the plugin's name.
- A site can now have two tags where one starts with the other, such as `java` and `javascript`, `go` and `golang`, or `CSS` and `CSS Grid`. Each tag gets its own page. Before, the build stopped with an error:

  ```text
  Error: taxonomy "tags" has duplicate term slugs: [java]
  ```

  The same goes for every other taxonomy. Two tags that would get the same page, such as `C++` and `C` (both `/tags/c/`), still stop the build.
- Two builds of the same site now give the same `sitemap.xml`. Before, the order of tag pages and other taxonomy pages could change from build to build.

  Taxonomies now come in order of their name, each with its own page first and then its terms by name. For a site with a `tags` taxonomy and the tags `go`, `css` and `html`:

  ```
  /
  /tags/
  /tags/css/
  /tags/go/
  /tags/html/
  ```

  When more than one taxonomy has no layout, the error now always names the first by name.
- On a taxonomy's index page, `term.url` is now always the address of the term's page. It was `/tags/go-tips/` even when the page was somewhere else, so the link was broken on a site with a taxonomy `permalink` or with languages:

  ```yaml
  languages:
    en:
      root: true
    fr: {}
  taxonomies:
    tags:
      permalink: "/topics/:slug/"
  ```

  `<a href="{{ term.url }}">` now gives `/topics/go-tips/` on the English index, and `/fr/topics/go-tips/` on the French one.
- The update notice now links to `https://alloyssg.dev/upgrade/`. Before, `alloy version --check`, and `alloy dev` and `alloy serve` with `updateCheck: true`, linked to `alloyproject.org`, a domain that isn't Alloy's. Earlier versions keep the old link: don't follow it, and use the new one to upgrade.
- `alloy dev` and `alloy serve` now use a folder of your site from the moment it's there. Before, only the folders that existed at startup were watched, and only a restart helped.

  - **A folder created later:** add a first `static/robots.txt` or `data/team.yaml` while the server runs, and the file is copied or loaded. Later edits in the folder are seen too.
  - **A folder moved away and back,** as a sync or a branch change can do: edits in it are seen again. When it's `content/`, the error in the browser goes away once the folder is back.

  This goes for the folders under `structure` and `passthrough`. A folder under `watch` still has to be there at startup, but it can go away and come back too.
- A build error no longer names the wrong file for a value. When a template or a partial gives `page` another meaning, the error now says that Alloy couldn't trace the value, where it named the page's front matter before. For example, `page` in this partial is `site.data.other`, not the page:

  ```liquid
  {% render 'card' with site.data.other as page, page: page %}
  ```

  ```text
    file:   layouts/card.liquid:1
    page:   content/post.md
    markup: {{ 10 | divided_by: page.n }}
    Alloy couldn't trace where the values on this line came from.
  ```

  The same goes for:

  - `{% increment page %}` and `{% decrement page %}`
  - a partial used by two names, such as `card` and `./card`, with different values
  - a loop over `page` with an `{% endfor %}` inside nested comments
  - `{% include 'cards/page' %}`: Liquid sets a variable named after the partial, so `page` is empty there
  - a key in brackets that Liquid works out from a text, such as `site.data.groups[page.key.first]`: it named the entry for the whole `page.key`

  The error also names the right file in more cases: in a partial used only as `./card`, in one used as `{% render 'card' with page as page %}`, and for a value from `_data.yaml` when there's a folder named `_data.yml` next to it. For a value in a page's data, it no longer names an `onAfterValidation` hook that sets the same value: pages get their data before that hook runs.

## v0.12.1 (2026-12-19)

- In a heading, blockquote or table render hook, `markup.inner` now keeps the HTML you wrote inside the element, the same as the page shows without the hook. Before, the hook showed that HTML as text.

  With a `render-table.liquid` hook and a `render-heading.liquid` hook that print `{{ markup.inner }}`:

  ```markdown
  ## Press <kbd>Ctrl</kbd> now

  | Key | Notes |
  |---|---|
  | Esc | one<br>two |
  ```

  Before:

  ```html
  <h2 id="press-kbdctrlkbd-now">Press &lt;kbd&gt;Ctrl&lt;/kbd&gt; now</h2>
  <td>one&lt;br&gt;two</td>
  ```

  Now:

  ```html
  <h2 id="press-kbdctrlkbd-now">Press <kbd>Ctrl</kbd> now</h2>
  <td>one<br>two</td>
  ```

  HTML in `markup.inner` follows `content.markdown.goldmark.unsafe`, as the rest of the page does. With `unsafe: false`, it's left out, with `<!-- raw HTML omitted -->` in its place, with or without a hook. If you don't want HTML from Markdown on your site, set `unsafe: false`.

  Nothing else changes: a heading's `markup.text`, a link's `markup.text`, an image's `markup.alt` and a code block's `markup.inner` are still escaped.

## v0.12.0 (2026-12-18)

### Minor Changes

- A Node plugin can now read the site's data as `alloy.data`, as a plugin without Node already could. It's the data templates read as `site.data`, after `onDataFetched`, and it's there in filters, shortcodes and hooks. In `alloy dev` it updates when a data file changes. Before, `alloy.data` was `undefined` in a Node plugin.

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

### Patch Changes

- Builds are faster on sites with a Node plugin that uses an `onPageRendered`, `onContentTransformed` or `onFormatRendered` hook, such as an SSR plugin. The more global data the site has in `data/`, the bigger the gain. You don't need to change anything: your hooks get the same page, can return the same thing, and the site's output is the same.

## v0.11.0 (2026-12-07)

### Minor Changes

- **Breaking:** A plugin that fails to load now fails the build, and the error names the file and why. Before, Alloy logged a warning, built the site without the plugin and exited 0, so every filter, shortcode and hook it registered was silently missing.

  With `plugins/shout.js` holding a syntax error:

  ```text
  # before: exit 0
  warning: plugin shout: eval failed: shout.js: SyntaxError: Unexpected token ';'
      at shout.js:2:25
  [alloy] Built 1 pages in 783ms

  # now: exit 1
  Error: plugin shout.js: eval failed: shout.js: SyntaxError: Unexpected token ';'
      at shout.js:2:25
  ```

  This covers a plugin with a syntax error, a Node plugin when Node isn't installed or when an import fails, a `.wasm` file that isn't WebAssembly, and a `.wasm` plugin with an `alloc` export that fails to instantiate. `alloy build` exits 1. `alloy serve` stops with exit code 1, at startup or when an edit breaks a plugin. `alloy dev` shows the error in its overlay and loads the plugin once you save the fixed file.

  Two kinds of file in `plugins/` aren't plugins, so they stay a warning and the build goes on: a `.js` or `.ts` file with no default export, and a valid `.wasm` file with no `alloc` export. The JavaScript engine decides what a default export is: one in a comment or a string doesn't count, and `export { plugin as default }` does. Alloy runs each file to find its default export, so a `.js` or `.ts` file fails the build when Alloy can't tell whether it's a plugin: it doesn't parse, it throws when it runs, or it runs on QuickJS (it has no `export const runtime = "node"`) and imports anything, even `node:fs` or a file next to it. A default export that isn't a function fails the build too. **Move helper files into a subfolder of `plugins/`,** such as `plugins/lib/`. Alloy never loads files in subfolders, and a plugin can still import them:

  ```javascript
  // plugins/tags.js
  import { tag } from "./lib/util.js";
  export const runtime = "node";
  export default function (alloy) {
    alloy.filter("tag", tag);
  }
  ```

  A helper left directly in `plugins/` that runs cleanly, with no imports on QuickJS, builds as before, with a warning that names it:

  ```text
  warning: plugin util.js: not loaded, it has no default export (move a helper file into a subfolder of plugins/)
  ```

### Patch Changes

- `alloy dev` now keeps an edited plugin after you edit a page. Saving a plugin rebuilt the site with the new code, but the next content edit rendered with the plugin as it was when `alloy dev` started. A plugin that was broken at startup and fixed later lost its filters, shortcodes and hooks again on the next content edit.

  With `plugins/mark.js` registering a filter `mark` and a page rendering `{{ "x" | mark }}`:

  | Step | Before | Now |
  |---|---|---|
  | start, the filter returns `"OLD-" + s` | `OLD-x` | `OLD-x` |
  | edit the plugin to return `"NEW-" + s` | `NEW-x` | `NEW-x` |
  | then edit the page | `OLD-x` | `NEW-x` |

  After each full rebuild, `alloy dev` loads the plugins again, runs each one's `onDevServerStart` hook once, and closes the ones it replaces, Node processes included. A filter, shortcode or hook a plugin registers inside `onDevServerStart` now works, at startup and after a reload; before, such a hook never ran, and a Node plugin's filter or shortcode was never found. Still, register them when the plugin loads where you can, and use `onDevServerStart` only to prepare data, which a full build never runs: one registered after the plugin timeout can stall or crash `alloy dev` (see "Register when the plugin loads" in the hooks docs). If a reload fails, the error shows in the browser overlay and the next change rebuilds the site and loads the plugins again. Ctrl-C stops `alloy dev` promptly even while a plugin load never finishes, and leaves no Node process behind.

  That includes a JS plugin running without Node or a `.wasm` plugin whose code loops forever. To make that possible, `alloy dev` runs those plugins in a mode where they can be stopped, which makes their code slower than in `alloy build`: in a measurement, a simple filter call took about twice as long, and a filter that loops heavily about eight times as long. Plugin loads took about the same time. Node plugins and `alloy build` are unchanged.
- `alloy dev` now acts on what a JS plugin's `onFileChanged` hook returns, with or without Node. Before, it ignored the result, so `invalidateByDependency` never rebuilt the pages that depend on the changed files, and `restart: true` never restarted a Node plugin.

  With a page hook that reads `elements/tag.txt` and declares it with `addDependencies`, and an `onFileChanged` hook that returns `{ invalidateByDependency: [...] }` for changes in `elements/`:

  | Step | Before | Now |
  |---|---|---|
  | start, `elements/tag.txt` holds `one` | `TAG:one` | `TAG:one` |
  | change `elements/tag.txt` to `two` | `TAG:one` | `TAG:two` |

  `restart: true` has limits, now in the hooks docs under `onFileChanged`. It only takes effect on a change that rebuilds, so return it with `invalidateByDependency` for a passthrough file. A restart doesn't run `onDevServerStart` again. And if a restart fails, the plugin is skipped without further errors until a later restart succeeds or the next full rebuild, for example when you save a plugin file.
- A plugins folder that exists but can't be read now fails the build, and the error names the folder and why. Before, Alloy logged a warning, built the site without its plugins and exited 0. This happened when `plugins` was a file instead of a folder, a symlink that loops, or a folder without read permission. A site with no plugins folder still builds as before.

  With `plugins` a file instead of a folder:

  ```text
  # before: exit 0
  warning: plugin discovery: reading plugins directory: open /my-site/plugins: not a directory
  [alloy] Built 1 pages in 1ms

  # now: exit 1
  Error: reading plugins folder: open /my-site/plugins: not a directory
  ```

  `alloy serve` stops with exit code 1, and `alloy dev` shows the error in its overlay until the folder is fixed, as for a plugin that fails to load.

## v0.10.0 (2026-12-05)

### Minor Changes

- Alloy now uses liquidgo v5, a port of Shopify Liquid 5.14, so templates give the results Shopify's Liquid gives where the old library differed:

  | Template | Before | Now |
  |---|---|---|
  | `{{ 0.1 \| plus: 0.2 }}` | `0.30000000000000004` | `0.3` |
  | `{{ 14 \| divided_by: 3 }}` | `4.666666666666667` | `4` |
  | `{{ "héllo" \| size }}` | `6` | `5` |
  | `{% if n == 100 %}` with `n` read from JSON | false | true |
  | `{{ page.tags \| join }}` with tags `a`, `b` | `a, b` | `a b` |
  | `{% if list contains "vip" %}` with `list` = `["vip_gold", "x"]` | true | false |
  | `{{ obj.size }}` on an object with 2 keys and no `size` key | empty | `2` |
  | `{% case k %}{% when "a" %}A{% when "a", "b" %}AB{% endcase %}` with `k` = `"a"` | `A` | `AAB` |

  Dividing two integers now gives an integer: write `14.0 | divided_by: 3` for a decimal result. `size`, `truncate`, `truncatewords`, `slice` and `capitalize` count characters, not bytes, so accented and non-Latin text isn't cut in the middle of a character. `date` follows Ruby's `strftime` and needs a format: `{{ page.date | date }}` with no format now fails the build with `wrong number of arguments (given 1, expected 2)`, where it used to print the date unformatted.

  A `for` loop over a long list is much faster. The old library copied everything a template had written so far each time a loop added to it. A 1,000-page site whose layout lists every page in its nav now builds in under a second instead of about 15 seconds, with the same output.

  A data file object answers key lookups, `.size` and `.first`, as before. On an object with no `keys` or `len` key of its own, `{{ data.keys }}` and `{{ data.len }}` now render nothing: the old library read them from Alloy's internal Go methods, and they were never documented. An object that has those keys still renders their values. Use `.size` for the number of keys, and a loop for the keys themselves, in file order:

  ```liquid
  {% for pair in site.data.nav %}{{ pair[0] }}{% unless forloop.last %}, {% endunless %}{% endfor %}
  ```

  Markup that doesn't parse, such as `{{ | broken_syntax }}`, still fails the build. An unknown tag is now reported as `Unknown tag 'name'`.

### Patch Changes

- Objects in `site.data` now keep their key order after an `onAfterValidation` hook, as they do after `onDataFetched`. Before, any `onAfterValidation` hook, even one that returned the cascade unchanged, made every object loop in sorted order: data files, plugin sources, and objects the hook built.

  ```javascript
  // plugins/hook.js
  export default function(alloy) {
    alloy.hook("onAfterValidation", {}, (payload) => ({ cascade: payload.cascade }));
  }
  ```

  With `data/nav.json` holding `{"home": "/", "blog": "/blog/", "docs": "/docs/", "about": "/about/"}`:

  | Template | Before | Now |
  |---|---|---|
  | `{% for pair in site.data.nav %}{{ pair[0] }} {% endfor %}` | `about blog docs home` | `home blog docs about` |

  As in any JavaScript object, array-index keys, which are whole numbers from `"0"` to `"4294967294"` without leading zeros, come first, in numeric order, whatever order the hook set them in. Every other key keeps the hook's order, including `"4294967295"` and above, `"07"`, `"-1"` and `"1.5"`.
- In `alloy dev`, list and tag pages now show a field that an `onContentLoaded` or `onDataCascadeReady` hook builds from a page's body, such as an excerpt, after you edit only that page's body. Before, a body-only edit re-rendered just that page, so lists kept the old value until a restart. With either hook, whatever its `pages:` scope, a body edit now re-renders the whole site, as a front matter edit already did. Without those hooks, a body edit still re-renders just that page.

  With a `tags` taxonomy, a hook setting `excerpt` from each page's `html`, and a tag layout printing `{{ p.title }}={{ p.excerpt }};` for each page, the tag page after changing post A's body from `first` to `second`:

  | | `/tags/x/` |
  |---|---|
  | Before | `TAG:A=first;B=bee;` |
  | Now | `TAG:A=second;B=bee;` |
- Node plugins no longer fail now and then with `writing to node: write |1: broken pipe`, `reading response header: EOF` or `Cannot find module '…/.alloy/bridge.mjs'`. Every Node process used to run the same `.alloy/bridge.mjs`. The worker pool starts its processes at the same time, so one could load the file while another was rewriting it, and one process stopping deleted the file another still needed. Each Node process now runs its own `.alloy/bridge-*.mjs`, which is deleted when that process stops.

  With `plugins.workers: 3` and an `onPageRendered` hook that appends `process.argv[1]`'s file name to each of 6 pages:

  | | Script each page names |
  |---|---|
  | Before | `bridge.mjs` on all 6 pages |
  | Now | `bridge-1777958012.mjs`, `bridge-677633929.mjs` and `bridge-802240434.mjs`, on 2 pages each |
- Collections and taxonomy terms are now sorted as the docs describe. Before, the build never sorted them: every list came out in file-name order, and `sortBy` and `order` under `collections:` did nothing. Lists on a site that relied on file order will reorder.

  - A collection sorts by its `sortBy` and `order`, `date` and `desc` by default. Pages without a date, or without the `sortBy` field, go last in both orders. Ties go by file path.
  - Another `sortBy` field compares as the `sort` filter compares, so `2` comes before `10`.
  - A taxonomy term's pages (`taxonomies.<name>.<term>` and `taxonomy.pages`) sort by date, newest first.
  - A page `onPagesReady` adds sorts by the `date` in its `frontMatter`.
  - `order` must be `"asc"` or `"desc"`, or the build fails.

  With posts A (2026-01-01), B (2026-03-01) and C (2026-02-01) tagged `x`, and guides G1 (`weight: 10`), G2 (`weight: 2`) and G3 (no weight) with `sortBy: weight` and `order: asc`:

  | List | Before | Now |
  |---|---|---|
  | `collections.posts` | `A;B;C;` | `B;C;A;` |
  | `collections.guides` | `G1;G2;G3;` | `G2;G1;G3;` |
  | `taxonomies.tags.x` | `A;B;C;` | `B;C;A;` |

  ```
  Error: validation error: collections.guides.order must be "asc" or "desc" (got "newest")
  ```
- Collections, taxonomy terms and pagination over a collection now show the fields `onContentLoaded` and `onDataCascadeReady` add. Before, they held each page as it was before those hooks, so a field a hook added was empty in `collections.<name>`, `taxonomies.<name>.<term>` and `pagination.items`, though `site.pages` showed it. In `alloy dev`, collections and taxonomy terms show them after each rebuild too.

  With posts A, B and C in a `blog` collection tagged `x`, a plugin whose `onContentLoaded` sets `loaded: 'L' + title` and whose `onDataCascadeReady` sets `cascaded: 'D' + title`, and a layout printing `{{ p.title }}={{ p.loaded }},{{ p.cascaded }};` for each page:

  | List | Before | Now |
  |---|---|---|
  | `collections.blog` | `A=,;B=,;C=,;` | `A=LA,DA;B=LB,DB;C=LC,DC;` |
  | `taxonomies.tags.x` | `A=,;B=,;C=,;` | `A=LA,DA;B=LB,DB;C=LC,DC;` |
  | `pagination.items` over `collections.blog`, two to a page | `A=,;B=,;` then `C=,;` | `A=LA,DA;B=LB,DB;` then `C=LC,DC;` |

  Which pages each list holds, and their order, are still decided before the hooks: a hook that changes a page's `tags` or `date` doesn't move it.
- After an `onDataFetched` or `onAfterValidation` hook, `.size` and `.first` now read each entry of `site.data` by where it came from. A data file's entry gives its key count and first pair, as without a hook. Every other entry, a data source or a key the hook adds, lets its own `size` and `first` keys win, as a source does without a hook. Before, `onDataFetched` made every entry read like a data file, and `onAfterValidation` made every entry, data files included, let its own keys win.

  ```javascript
  // plugins/hook.js
  export default function(alloy) {
    alloy.hook("onDataFetched", { data: ["*"] }, (data) => ({ ...data, extra: { size: "XL" } }));
  }
  ```

  With `data/nav.json` holding `{"home": "/", "blog": "/blog/", "docs": "/docs/"}`, and a plugin source `plan` returning `{ size: "large", first: "monthly", price: 9 }`:

  | Template | Before | Now |
  |---|---|---|
  | `{{ site.data.nav.size }}` | `3` | `3` |
  | `{{ site.data.plan.size }} {{ site.data.plan.first }}` | `3 sizelarge` | `large monthly` |
  | `{{ site.data.extra.size }}` | `1` | `XL` |

  The same hook as `onAfterValidation`, returning `{ cascade: { ...payload.cascade, extra: { size: "XL" } } }`, gave `{{ site.data.nav.first }}` nothing before. It now gives the file's first pair, `home/`.
- In `alloy dev`, data sources now stay in `site.data` after you edit a data file. Before, the rebuild reloaded `site.data` from the data files alone, so every plugin, REST and GraphQL source was missing until a restart. The rebuild now keeps each source as it was last fetched, at startup or on the last full rebuild, without fetching it again. `onDataFetched` runs again on the result, and `alloy.data` in QuickJS plugins sees the sources too.

  With a plugin source `plan` returning `{ name: "pro", price: 9 }`, a data file `data/site.json`, and a layout printing `DATA[{{ site.data.site.title }}] PLAN[{{ site.data.plan.name }}]`:

  | In `alloy dev` | Before | Now |
  |---|---|---|
  | At startup | `DATA[one] PLAN[pro]` | `DATA[one] PLAN[pro]` |
  | After editing `data/site.json`, then the page | `DATA[two] PLAN[]` | `DATA[two] PLAN[pro]` |

  Editing `data/site.json` alone doesn't re-render this page, before or now, so the second row edits the page too.
- In `alloy dev`, after a rebuild drops an `onContentLoaded` or `onDataCascadeReady` hook's changes, the next rebuild now re-renders every page and regenerates the taxonomy pages. A hook's changes are dropped when it fails, runs past its time limit, returns the wrong number of pages, or returns an entry that matches no page. Before, the pages rendered without the hook's fields stayed that way until they changed or `alloy dev` restarted, even once the hook worked again. The full re-render stays pending until a rebuild applies every content hook's changes. A one-shot `alloy build` is unaffected.

  With a `tags` taxonomy, an `onContentLoaded` hook setting `excerpt` from each page's `html`, and a tag layout printing `{{ p.title }}={{ p.excerpt }};` for each page:

  | Step in `alloy dev` | `/tags/x/` before | `/tags/x/` now |
  |---|---|---|
  | Start | `TAG:A=first;B=bee;` | `TAG:A=first;B=bee;` |
  | The hook throws while post A's body changes to `second` | `TAG:A=;B=;` | `TAG:A=;B=;` |
  | The hook works again; edit a layout only another page uses | `TAG:A=;B=;` | `TAG:A=second;B=bee;` |
- What an `onContentLoaded` or `onDataCascadeReady` hook returns now reaches each page made from a paginated file. Before, Alloy matched each returned entry to a page by its source file's path alone. Every page from one paginated file has that path, so every entry landed on the last of them, and the other pages got nothing. Each entry now goes to the page with its `path` and `url`, in `alloy build` and `alloy dev` alike.

  ```javascript
  // plugins/badge.js
  export default function(alloy) {
    alloy.hook('onContentLoaded', { pages: true }, (pages) =>
      pages.map(p => ({ ...p, frontMatter: { ...p.frontMatter, badge: 'for ' + p.url } })));
  }
  ```

  With `content/team.md` paginating Ann, Bob and Cy, one page each, and a layout printing `badge=[{{ page.badge }}]`:

  | Page | Before | Now |
  |---|---|---|
  | `/team/ann/` | `badge=[]` | `badge=[for /team/ann/]` |
  | `/team/bob/` | `badge=[]` | `badge=[for /team/bob/]` |
  | `/team/cy/` | `badge=[for /team/cy/]` | `badge=[for /team/cy/]` |

  `onDataCascadeReady` entries now have `url` too. A hook that builds its entries from the ones it gets, as above, needs no change. An entry with no `url`, or one no page has, is still matched by `path` when only one page has that path. Each page must now get exactly one entry. When an entry can't be placed on one page, because several pages share its path, no page has its path, its `url` is another page's, or another entry already went to that page, or when an entry isn't an object, such as `null`, `alloy build` now fails with an error. Before, such an entry went to the last page with that path, or was dropped:

  ```text
  Error: plugin hook onContentLoaded: an entry for team.md has no url, and 3 pages have that path: give each entry the url of the page it is for
  ```
- In `alloy dev`, what an `onContentLoaded` or `onDataCascadeReady` hook adds to pages now stays on every page after a rebuild. Before, a rebuild ran these hooks only on the pages it re-rendered, so every other page lost what they added, for example in a layout that lists `site.pages`.

  ```javascript
  // plugins/badge.js
  export default function(alloy) {
    alloy.hook('onContentLoaded', { pages: true }, (pages) =>
      pages.map(p => { p.frontMatter.badge = 'hooked'; return p; }));
  }
  ```

  With three pages, A, B and C, and a layout printing `{% for p in site.pages %}{{ p.title }}={{ p.badge }} {% endfor %}`:

  | In `alloy dev` | Before | Now |
  |---|---|---|
  | First build | `A=hooked B=hooked C=hooked` | `A=hooked B=hooked C=hooked` |
  | After editing `a.md` | `A=hooked B= C=` | `A=hooked B=hooked C=hooked` |

  Each rebuild runs both hooks again on every page, as a full build does, and `onContentLoaded` gets every page's rendered body. A rebuild still lays out and writes only the pages it re-renders.
- A hook that finishes after its time limit (`plugins.timeout`) now always counts as a timeout. Alloy drops its result, keeps the payload from before the hook and logs one timeout warning, and a late error no longer fails the build. Before, when the result and the time limit were both ready by the time Alloy checked, it picked one at random, so now and then a late result was used with no warning, or a late error failed the build. A hook that returns in time keeps its result, and its error still fails the build, even if Alloy reads it after the limit, for example on a busy machine. This applies to every hook with a time limit, per-page and batch hooks alike.
- Large sites build much faster. Alloy used to copy every page into `site.pages` for every page it rendered, once per layout, whether or not a template read it. It now builds the list only when a template reads `site.pages`, once per render pass.

  On a plain blog with a two-layout chain, with the same output:

  | Pages | Before | Now |
  |---|---|---|
  | 1,000 | 1.21s | 0.12s |
  | 4,000 | 11.3s | 0.37s |
  | 4,000, with a layout that reads `site.pages` | 11.0s | 0.64s |

  Templates read `site` and `site.pages` as before, with three exceptions that count or test the keys of `site` itself:

  | Template | Before | Now |
  |---|---|---|
  | `{{ site \| size }}` | the number of keys in `site` | `0` |
  | `{% if site contains "title" %}`, or any other key | true | false |
  | `{{ site["size"] }}` | nothing | the number of keys in `site` |

  `{{ site.size }}` still gives the number of keys in `site`.
- Objects that a Node plugin gives back now keep their key order, as they do on QuickJS. Before, a Node hook or data source scrambled the order, differently on each build, and a Node filter's result came back sorted A to Z.

  ```javascript
  // plugins/p.js
  export const runtime = "node";
  export default function(alloy) {
    alloy.hook("onDataFetched", { data: ["*"] }, (data) => data);
    alloy.filter("sizes", () => ({ small: "S", medium: "M", large: "L" }));
  }
  ```

  With `data/nav.json` holding `{"home": "/", "blog": "/blog/", "docs": "/docs/", "about": "/about/", "contact": "/contact/"}`:

  | Template | Before, three builds | Now |
  |---|---|---|
  | `{% for pair in site.data.nav %}{{ pair[0] }} {% endfor %}` | `about contact home blog docs`, `home blog docs about contact`, `blog docs about contact home` | `home blog docs about contact`, every build |
  | `{% assign s = "x" \| sizes %}{% for pair in s %}{{ pair[0] }} {% endfor %}` | `large medium small` | `small medium large` |

  This covers objects at every level, from hooks (including those run in parallel), data sources (`alloy.source`) and filters. A data source with `cache` set gives the same order on a later build that reads it back from `.alloy/fetch-cache/`, where before it came back sorted A to Z. A data source's or filter result's own `size` and `first` keys still win.

  One exception: the bridge between Alloy and Node can send an `html` or `content` string apart from the rest of a hook's message, and when it does, that field comes last among the object's keys, in what the hook receives and in what it returns.
- On a page that paginates a collection, the name set by `pagination.as` (`item` by default) now shows the fields `onContentLoaded` and `onDataCascadeReady` add, as `pagination.items` does. Before, it held a copy of the items made before those hooks, so a field a hook added was empty in it. This works with `perPage: 1` too, where the name holds one item, and in `alloy dev` rebuilds.

  With posts A, B and C in a `blog` collection, a plugin whose `onContentLoaded` sets `loaded: 'L' + title` and whose `onDataCascadeReady` sets `cascaded: 'D' + title`, and a layout printing `{{ p.title }}={{ p.loaded }},{{ p.cascaded }};` for each item:

  | Page | Before | Now |
  |---|---|---|
  | `as: posts`, two to a page | `A=,;B=,;` then `C=,;` | `A=LA,DA;B=LB,DB;` then `C=LC,DC;` |
  | `as: member`, `perPage: 1` | `A=,` | `A=LA,DA` |
  | No `as:` (`item`), `perPage: 3` | `A=,;B=,;C=,;` | `A=LA,DA;B=LB,DB;C=LC,DC;` |

  Front matter filled in from the item, such as `title: "One {{ member.title }}"` or a permalink, still uses the item as it was before the hooks.
- QuickJS plugin filters now receive and return lists and objects as JavaScript values, as Node filters do. Before, a QuickJS filter, the default runtime, got anything but text, a number or `true`/`false` as Go's debug text, and an array or object it returned came back as text, with no error.

  ```javascript
  // plugins/filters.js
  export default function(alloy) {
    alloy.filter("keys", (obj) => Object.keys(obj));
    alloy.filter("summary", (tags) => ({ count: tags.length, first: tags[0] }));
  }
  ```

  With `data/nav.json` holding `{"home": "/", "blog": "/blog/", "about": "/about/"}` and `tags: [go, liquid]` in front matter:

  | Template | Before | Now |
  |---|---|---|
  | `{{ site.data.nav \| keys \| join: ", " }}` | `0,1,2,…,57` | `home, blog, about` |
  | `{% assign s = page.tags \| summary %}{{ s.count }} tags, first {{ s.first }}` | ` tags, first [` | `2 tags, first go` |

  Also:
  - A date arrives as text in RFC 3339 form, `2024-01-02T00:00:00Z`.
  - An integer too big for 32 bits keeps its value, up to 2^53: `3000000000` used to arrive as `-1294967296`. Past 2^53 an integer arrives as the nearest number JavaScript can hold, as on Node: `9007199254740993` arrives as `9007199254740992`.
  - Nothing arrives as `null`, not the text `<nil>`.
  - A data file object's keys arrive in file order, and on QuickJS a returned object keeps its key order.
  - A returned object's own `size` and `first` keys win over the object's size and first pair, as on Node.

  The plugin docs now describe what a filter receives and returns.
- A plugin shortcode used as a block no longer fails the build with `Unknown tag 'end<name>'` when a partial or the spacing of its end tag differs from what the page uses:

  - **Partials decide for themselves.** A partial loaded with `{% render %}` or `{% include %}` can use a shortcode as a block while the page uses it inline, the other way round, or when the page doesn't use it at all. Before, a partial followed the page that included it.
  - **Any spacing Liquid accepts closes a block:** `{%endbox%}`, `{%-endbox-%}` and `{%   endbox   %}`, not only `{% endbox %}` and `{%- endbox %}`.

  An `{% endname %}` closes the nearest open use of the same name before it. In `{% box "a" %}x{% box "b" %}y{% endbox %}`, `box "a"` is inline and `box "b"` is a block, so the page renders both. Before, `box "a"` took everything up to `{% endbox %}` as its body, including `{% box "b" %}` as text.
- The `sort` filter and a collection's `sortBy` now put every number before every text value, so the result no longer depends on the order the items come in. Numbers include integers, floats and strings of digits only; anything else sorts as text, after the numbers. Missing values still go last. With `order: "desc"`, a collection puts text first, Z to A, then numbers, largest first, and missing values stay last.

  With three pages in a `guides` collection whose `weight` is `"2"`, `10` and `"1a"`, `collections.guides | sort: "weight"` gives:

  | Pages, in path order | Before | Now |
  |---|---|---|
  | `"2"`, `10`, `"1a"` | `2 10 1a` | `2 10 1a` |
  | `"1a"`, `10`, `"2"` | `10 1a 2` | `2 10 1a` |
  | `"2"`, `"1a"`, `10` | `1a 2 10` | `2 10 1a` |

  A collection with `sortBy: "weight"` and `order: "asc"` gives the same order as the filter. A collection's `order` defaults to `"desc"`, which gives `1a 10 2`.
- The `sort` filter and a collection's `sortBy` now compare every number by its exact value, however large: integers, floats and strings of digits only, in any mix. Before, they compared as floating-point numbers, so whole numbers above 2^53 (9007199254740992) could compare as equal and keep their input order, and an integer and a float near 2^53 could come out in the wrong order. `-.inf` now sorts before every other number and `.inf` after them, and `.nan` after every other number, before text.

  An unquoted front matter integer past 18446744073709551615 (2^64 − 1) is read as a float whenever it can be (up to roughly 1.8 × 10^308) and keeps only about 16 significant digits, so `18446744073709551616` and `18446744073709551617` sort as equal. Quote such a number (`"18446744073709551617"`) to sort by every digit.

  With two pages in a `g` collection, in this path order, `collections.g | sort: "weight"` gives:

  | `weight` values | Before | Now |
  |---|---|---|
  | `9007199254740993`, `9007199254740992` | `9007199254740993 9007199254740992` | `9007199254740992 9007199254740993` |
  | `"100000000000000000000"`, `"99999999999999999999"` | `100000000000000000000 99999999999999999999` | `99999999999999999999 100000000000000000000` |
  | `9007199254740993`, `"9007199254740992"` | `9007199254740993 9007199254740992` | `9007199254740992 9007199254740993` |
  | `9007199254740993`, `9007199254740992.0` | `9007199254740993 9007199254740992` | `9007199254740992 9007199254740993` |
  | `10000000000000000000`, `9999999999999999999` | `10000000000000000000 9999999999999999999` | `9999999999999999999 10000000000000000000` |
  | `.nan`, `1` | `NaN 1` | `1 NaN` |

  With five pages weighted `.inf`, `-.inf`, `.nan`, `1` and `"a"`, the filter gave `-Infinity Infinity NaN 1 a` and now gives `-Infinity 1 Infinity NaN a`.

  A collection with `sortBy: "weight"` and `order: "asc"` gives the same order. The default, `order: "desc"`, gives the reverse.
- Inline tables in a TOML array now keep their own key order when a later element of an array of tables writes `[[table]]`s at the same path. Before, every inline table there came out in the first one's order.

  With `data/t.toml` holding:

  ```toml
  [[rev]]
  x = [{b = 1, a = 2}, {a = 3, b = 4}]

  [[rev]]
  [[rev.x]]
  z = 1
  a = 2
  ```

  `{{ site.data.t.rev | json }}` gives:

  | | `rev` |
  |---|---|
  | Before | `[{"x":[{"b":1,"a":2},{"b":4,"a":3}]},{"x":[{"z":1,"a":2}]}]` |
  | Now | `[{"x":[{"b":1,"a":2},{"a":3,"b":4}]},{"x":[{"z":1,"a":2}]}]` |
- Inline tables in a TOML array now keep their own key order. Before, every table after the first came out in the first table's order, and a key the first table didn't have went last.

  With `data/t.toml` holding:

  ```toml
  items = [{z = 1, a = 2}, {a = 3, z = 4}]
  shift = [{b = 1, c = 2}, {a = 3, b = 4}]
  ```

  and a layout with `{% for it in site.data.t.items %}({% for p in it %}{{ p[0] }} {% endfor %}){% endfor %}`:

  | Array | Before | Now |
  |---|---|---|
  | `items` | `(z a )(z a )` | `(z a )(a z )` |
  | `shift` | `(b c )(b a )` | `(b c )(a b )` |

  This holds at any depth: inline tables inside them, dotted keys, and inline arrays inside a `[[table]]` element. Arrays of tables (`[[rows]]`) already kept each table's order.
- `alloy dev`'s live reload now uses `github.com/gorilla/websocket` at the commit that fixes [GO-2026-6278](https://pkg.go.dev/vuln/GO-2026-6278), in place of v1.5.3. The advisory is a weak random number generator for the WebSocket mask key. `govulncheck` passes again.

## v0.9.0 (2026-11-17)

- Building Alloy from source with `go install` now requires Go 1.26 or later. Go 1.25 no longer gets security fixes, and the newest Go 1.25 release has 12 known vulnerabilities in standard library code that Alloy calls, in `net/http`, `crypto/tls`, `crypto/x509`, and `net/textproto`. Release binaries are now built with the newest Go 1.26 patch, which fixes all of them.

## v0.8.0 (2026-11-17)

### Minor Changes

- Running `alloy build`, `alloy dev`, or `alloy serve` from a directory without a config file produces an actionable error instead of falling back to empty defaults. The error includes the directory Alloy searched, the expected file names (`alloy.config.yaml`, `.yml`, `.toml`, `.json`), and a `--config` suggestion for non-standard layouts.

  When `--config` points to a file that does not exist, the error reports the specified path without repeating the `--config` suggestion.
- **Breaking:** Alloy now refuses to write outside your project. `build.output` must resolve inside the project root, and a passthrough `to` must resolve inside the output directory. Both were unchecked, so a config file could scatter files anywhere on disk while the build reported success.

  ```yaml
  passthrough:
    - from: vendor
      to: "../../somewhere-else"    # wrote outside the project, exit 0
  ```

  ```text
  Error: validation error: passthrough[0].to: path "../../somewhere-else" writes outside the output directory
  Error: validation error: build.output: path "../../elsewhere" writes outside the project root
  ```

  An absolute `to` is rejected rather than quietly reinterpreted. `to: "/srv/assets"` used to become `_site/srv/assets/…` — a path you never asked for.

  **The most dangerous case this closes is `build.output: "."`.** That made the project its own output directory, and because `build.clean` defaults to true, the build deleted your content, layouts, and config file, then reported success. Any value that resolves to the project root is now rejected, however it is written.

  **Reading from outside the project still works, and is unchanged.** A passthrough `from` may be absolute or use `../` to share assets across projects — that is a deliberate feature. The rule is about direction: Alloy may read from anywhere you point it, but only writes where you'd expect.

  Paths are checked after they are resolved, so `to: "subdir/../dist"` is still fine — it lands inside the output directory. Only escaping the boundary is an error.

  Validation runs before anything is created or cleaned, so a rejected config leaves your files untouched.
- YAML and TOML data files now keep the key order you wrote them in, the way JSON already did. Renaming a file no longer reorders it:

  ```yaml
  # data/nav.yaml
  home: /
  products: /products/
  pricing: /pricing/
  docs: /docs/
  ```

  ```liquid
  {% for pair in site.data.nav %}
    <a href="{{ pair[1] }}">{{ pair[0] }}</a>
  {% endfor %}
  ```

  That renders `home, products, pricing, docs`. Previously it rendered `docs, home, pricing, products` — alphabetical — while the identical file saved as `nav.json` rendered in file order. Saving the same content as `.yaml`, `.toml` or `.json` now gives the same result.

  Plugins see the same order. `Object.keys(alloy.data.nav)` returns the keys as written, for every format:

  ```javascript
  export default function (alloy) {
    alloy.shortcode("nav", () => Object.keys(alloy.data.nav).join(", "));
  }
  ```

  Two things deliberately stay as they are. The `_data.yaml` directory cascade still sorts, because it merges each file into the one above it. CSV keeps its row order and has no column order to preserve.

  Everything else about loading is unchanged: dates still load as dates, numbers as numbers, duplicate keys and merge keys (`<<: *anchor`) behave exactly as before.
- **Breaking:** `onPageRendered` and `onContentTransformed` hooks must return the page object with `html` as a string. A hook that returns anything else now fails the build, and the error names that plugin and the page:

  ```text
  Error: plugin hook onPageRendered: plugin "00-seo" returned no "html" for /about/ — return the page object (return page;)
  ```

  Previously a hook that forgot to return the page didn't fail where the mistake was. It handed the next plugin a page with no `html`, and *that* plugin crashed and took the blame:

  ```text
  Error: plugin hook onPageRendered: item 0: hook "onPageRendered": TypeError: cannot read property 'includes' of undefined
      at <anonymous> (01-transforms.js:2:36)
  ```

  The same plugin running on its own built silently and kept the original HTML, so whether a plugin worked depended on which other plugins happened to be installed. Now it fails the same way wherever it runs.

  The fix is to return the page:

  ```javascript
  alloy.hook("onPageRendered", {}, (page) => {
    page.html = page.html.replace("<body>", '<body data-ready="true">');
    return page;
  });
  ```

  Returning the HTML as a bare string is no longer supported on either hook. Set `page.html` and return the page instead:

  ```javascript
  // before
  return page.html.replace(...);
  // after
  page.html = page.html.replace(...);
  return page;
  ```

  An empty string (`page.html = ""`) is still a valid result. On `onContentTransformed`, a hook may return `{ toc }` without `html` when every hook on the site is scoped to fields that leave out `html`, such as `pageFields: ["toc"]`; it must still return an object. In `alloy dev` the error is logged as a warning and the server keeps running, as for any hook error.

  `onFormatRendered` is unchanged.
- The `json` filter takes an optional indent, so a nested data file can be read without pasting it into another tool. A number is that many spaces, and a string of spaces or tabs is used as written:

  ```liquid
  <pre>{{ site.data.nav | json: 2 }}</pre>
  ```

  ```html
  <pre>{
    "home": "/",
    "products": "/products/"
  }</pre>
  ```

  The rules follow the `space` argument of JavaScript's `JSON.stringify`. A number is cut toward zero (`2.9` is 2) and capped at 10, and a string is cut to its first 10 characters. A number below 1, an empty string, or any other argument means no indent. Data file objects keep their file order at every level, and `<`, `>` and `&` inside strings stay escaped.

  Previously `json` always printed one line. With no argument it still does, so existing templates print exactly what they did before.
- **Breaking:** A page that names a layout that doesn't exist now fails the build, whether the name is in front matter, in a `_data.yaml` cascade, or extension-bearing like `layout: "missing.html"`. The error names the layout and the page:

  ```text
  Error: layout "nonexistent" not found for page "about.md"
  ```

  Previously the build logged a warning, wrote the page without its layout, and exited 0, so the broken page was easy to miss.

  Fix the name, add the layout, or set `layout: false` to build the page without one. `alloy dev` shows the error in its overlay when it rebuilds.
- **Breaking:** Two sources writing the same output path is now a build error, whatever kind of file it is. Previously only rendered pages, taxonomy pages, and plugin-registered outputs were checked — files copied from `static/`, `assets/`, a passthrough mapping, or alongside your content were not, so a collision between them quietly resolved by copy order and the last one written won.

  The worst case was silent: a stray `content/about/index.html` sitting next to `content/about.md` replaced your rendered About page, and the build still reported success.

  ```text
  Error: output path conflict detected:
    css/styles.css is claimed by:
      1. static/css/styles.css
      2. assets/css/styles.css
      3. passthrough "vendor-css" → "css"
      4. content/css/styles.css (colocated)

  Resolve by renaming one source, adjusting a passthrough "to" path, or removing one source.
  ```

  Every claimant is listed, and every conflict is reported — not just the first one, so you can fix them in one pass rather than one build at a time.

  **Sharing a directory is still fine.** Only identical paths collide. `static/css/` and a passthrough writing into `css/` merge exactly as before, as long as the filenames differ.

  A passthrough file that an `exclude` pattern skips is never copied, so it never conflicts with anything.

  `alloy dev` and `alloy serve` check too, when a static, asset or passthrough file changes while the server is running. The check waits until the whole batch of file changes is applied, as a build of the final files would. A batch is the changes that arrive less than 50 ms apart, so replacing a file in one go (adding the new one and deleting the old, as a `git checkout` can) is not a conflict:

  ```text
  assets/site.css created, then static/site.css deleted
  GET /site.css   200  (the asset)
  ```

  If the add and the delete land in separate batches, the add is checked while the old file is still there, so it is a conflict. A conflict still there at the end of the batch is handled the way each command handles a build error. `alloy serve` stops with exit code 1, as `alloy build` would. `alloy dev` skips that one copy instead of overwriting, shows the conflict in the browser error overlay and keeps running; the next rebuild clears the overlay once you resolve it.

  **You may need to change something.** A site that builds today can start failing — those are the collisions that were already losing a file without telling you. Rename one of the sources, or point the passthrough `to` somewhere else.
- **Breaking:** On pages generated with `perPage: 1`, a front-matter field that fails to parse or render now fails the build. The error names the page, the field and the Liquid error:

  ```yaml
  # content/team.md
  title: "{{ member.name | upcse }}"
  ```

  ```text
  Error: front matter interpolation for team.md field "title": liquid render error in _fm_title: Liquid error: undefined filter upcse
  ```

  Previously the build logged a warning, kept the field as written, and exited 0, so every generated page shipped with the raw `{{ member.name | upcse }}` in its title.

  Fix the filter or the template in that field. `alloy dev` shows the error in its overlay when it rebuilds.
- Block shortcodes can take their content raw. Add `>` after the opening delimiter and Alloy hands the body to your shortcode exactly as you wrote it, skipping Markdown entirely.

  ```liquid
  {%> helmet %}
  <script type="application/ld+json">
    { "@context": "https://schema.org", "name": "Alloy -- fast & extensible" }
  </script>
  {% endhelmet %}
  ```

  Without the `>`, Markdown rewrites that content before the shortcode ever sees it — `<` and `&` become entities, `--` becomes an en dash, indented lines turn into code blocks, and `unsafe: false` strips the `<script>` altogether.

  Close tags are unchanged: `{% endname %}` as always. Only the open tag takes the `>`, so the same shortcode can take raw content on one page and Markdown-formatted content on another with no change to how it's registered and no plugin API to learn.

  A raw body passes through even when `goldmark.unsafe` is `false`. That is the point — script and structured data are what the feature is for — but it does mean you are opting that one block out of HTML sanitizing, so use it with content you control.

  Raw blocks nest, so a matching `{% name %}` / `{% endname %}` pair inside the body will not close the block early. A block you forget to close fails the build and tells you where to look:

  ```text
  content transformation: blog/post.md: unterminated raw block shortcode {%> helmet %} opened at line 12: expected {% endhelmet %}
  ```

  This applies to Markdown files. Shortcode content in `.html` files already reaches your shortcode untouched, so there is nothing to opt out of there.
- **Breaking:** Go templates are no longer supported. Liquid is the only template engine.

  - The `templates.engine` setting is gone. A `templates:` block left in your config is ignored, whatever its value, and the site builds with Liquid.
  - Layouts and partials are Liquid. Alloy still looks for `name.liquid` first, then `name.html`, and reads a `.html` file as Liquid.
  - Render hooks are `.liquid` files only. A `layouts/_markup/render-link.html` is no longer a hook.
  - The `safeHTML`, `safeCSS`, `safeJS`, `safeURL` and `safeHTMLAttr` filters are removed. A template that still uses one fails the build with `undefined filter safeHTML`. Liquid prints values as written, so the filter isn't needed.
  - `{{% name %}}` block shortcodes and the `{{%> name %}}` raw marker are removed. Use `{% name %}` … `{% endname %}` and `{%> name %}`. A `{{% name %}}` line in Markdown is no longer a shortcode: Liquid reads it as an output tag and prints nothing.
- **Breaking:** `alloy serve` now stops with exit code 1 on any error that fails `alloy build`. That covers a rebuild after a file change, and an output path conflict when a changed static, asset or passthrough file is copied, as well as the startup build. The server prints the error, removes its lockfile and exits:

  ```text
  Error: rebuild failed: layout "nonexistent" not found for page "about.md"
  ```

  ```text
  Error: output path conflict: about/index.html is claimed by content/about.md and static/about/index.html
  ```

  Previously a failed rebuild left `alloy serve` running over an emptied `_site`, so every page returned 404 and the error showed only in the terminal. A changed static, asset or passthrough file was copied over whatever was already at its path, with no check at all, although `alloy build` fails on the same conflict.

  Fix the error and start `alloy serve` again. A rebuild that succeeds keeps the server running, as before.

### Patch Changes

- A build that fails validation no longer deletes your previous output. Alloy used to empty the output directory before it checked the build was valid, so a conflict or a plugin error left you with nothing — the new build refused, and the old one was already gone.

  This is most visible in `alloy dev`. A colliding file added mid-session is handled without a full rebuild, so the site keeps serving. But the next change that triggers a full rebuild — a plugin or component edit, unrelated to the colliding files — used to take every page down until you fixed the conflict:

  ```text
  _site after the failed rebuild:   empty
  GET /about/                        404
  ```

  Now the previous output stays put and the site keeps serving while you fix it:

  ```text
  _site after the failed rebuild:   all pages intact
  GET /about/                        200
  ```

  The error is unchanged — you still get the same message naming what collided.

  This covers failures Alloy catches *before* it starts rendering: output path conflicts, alias and permalink problems, and errors from `onAfterValidation`. A failure while rendering — a broken template, a filter that throws — still happens after the clean, so the output directory is emptied in those cases.

  `build.clean: false` is unchanged and still skips cleaning entirely.
- `alloy dev` now picks up `_data.yaml` edits without a restart. Adding, changing or deleting a `_data.yaml` or `_data.yml` re-renders every page in that folder and its subfolders, using the folder data on disk:

  ```yaml
  # content/blog/_data.yaml
  badge: two   # was: one
  ```

  ```text
  GET /blog/p/        badge=[two]
  GET /blog/deep/q/   badge=[two]
  GET /docs/guide/    badge=[docs]   (not re-rendered)
  ```

  Previously `alloy dev` read every `_data.yaml` once, at startup. An edit, including a misspelled `layout`, changed nothing in the browser until you restarted `alloy dev`, even after you edited a page in that folder.

  No change is needed on your side. Edits to files in `data/` were already picked up.
- While a build error is active, `alloy dev` shows it on missing pages too. A page that returns 404 is an HTML page with the error overlay, and it reloads once the error is fixed:

  ```text
  GET /n1/   404   <div id="alloy-error-overlay"> … layout "nonexistent" not found for page "n5.md"
  ```

  Previously a failed full rebuild emptied `_site`, and every page answered with a bare `404 page not found`. The error showed only in the terminal, and the page didn't reload after the fix.

  The status stays 404. With no active error, and always in `alloy serve`, the 404 is unchanged.
- `alloy dev` never reports success while most of the site is missing. After a full rebuild fails, the next rebuild is full too, whatever changed, so `rebuild complete` means the whole site is back:

  ```text
  rebuild failed: layout "nonexistent" not found for page "n5.md"
  rebuild complete
  GET /n1/  /n12/  /site.css  /sitemap.xml   200
  ```

  Previously a full rebuild that failed left `_site` empty, and the edit that fixed it ran a small rebuild that rendered only the changed page. It reported `rebuild complete (incremental)` and cleared the error while every other page, the static files and `sitemap.xml` still returned 404 until you restarted `alloy dev`. The same happened when the startup build failed.

  No change is needed on your side. A full rebuild is the startup build, a plugin or component change, or a batch of more than 10 file changes (an editor can report one save as more than one change) that needs a rebuild. A batch needs a rebuild when it includes anything other than static, asset and passthrough files, when a plugin's `onFileChanged` hook returns `invalidateByDependency` paths, or when the last full rebuild failed. Any other batch is only copied, however many files it has.
- `alloy dev` keeps list pages and tag pages current. On a site with a collection or a taxonomy, changing a page's front matter, or adding or removing a page, re-renders the whole site and regenerates the taxonomy pages:

  ```yaml
  # content/blog/one.md
  title: One edited   # was: One
  tags: [fresh]       # was: [a]
  ```

  ```text
  GET /             <li>One edited</li> <li>Two</li>
  GET /tags/fresh/  200  <li>One edited</li>
  ```

  Previously only the edited page was re-rendered. A page that lists others through `collections` or a taxonomy kept the old list, and a new tag got no page (`/tags/fresh/` returned 404) until you restarted `alloy dev`.

  An edit that changes only a page's body still re-renders just that page, plus any page that declared it as a dependency. A tag page whose last page leaves is deleted, as a full build would leave it out.

  A site with no collection or taxonomy stays incremental: only the edited page re-renders, plus any page that declared it as a dependency. On such a site, a page that lists others through `site.pages`, such as a nav menu, keeps the old values until that page is re-rendered (when you edit it, for example) or the next full rebuild, such as a restart of `alloy dev`.

## v0.7.0 (2026-07-27)

### Minor Changes

- **Breaking:** WASM plugins must return a packed `i64` (`result = ptr << 32 | len`) from all data-returning exports (`filter`, `shortcode`, `hook`, `hooks`, `last_error`). Alloy rejects the previous multi-value `(result i32 i32)` form at load time.

  Rust:

  ```rust
  #[no_mangle]
  pub extern "C" fn filter(ptr: i32, len: i32) -> u64 {
      // ... transform input ...
      ((result_ptr as u64) << 32) | (result_len as u64)
  }
  ```

  TinyGo (build with `-target wasm-unknown`, not `-target wasi`):

  ```go
  //export filter
  func filter(ptr, length int32) uint64 {
      // ... transform input ...
      return (uint64(resultPtr) << 32) | uint64(resultLen)
  }
  ```

  AssemblyScript (build with `--runtime stub --use abort=`):

  ```typescript
  export function filter(ptr: i32, len: i32): u64 {
    // ... transform input ...
    return (u64(resultPtr) << 32) | u64(resultLen);
  }
  ```

  Load-time validation checks every data-returning export's signature. Modules using the old multi-value ABI or the sret form (`(param i32 i32 i32) -> ()` produced by Rust >= 1.82 and TinyGo tuple returns) get an error naming the export and its actual signature.

  The packed form works with current Rust, TinyGo, and AssemblyScript without unstable compiler flags.

### Patch Changes

- Fix WASM and Node hooks losing `url`, `path`, and `frontMatter` when chained with other hooks on the same event. A QuickJS hook chaining after a WASM or Node hook received only the mutable field (`html` or `content`) — context fields were silently dropped. All three runtimes now preserve context through the full hook chain.
- Fix plugin filter and shortcode call errors being silently swallowed during template rendering. A filter that throws now fails the build with the filter name and source file path in the error message, instead of passing through the original input unchanged. Shortcode errors fail instead of producing empty output.

  Previously, `{{ "hello" | myFilter }}` where `myFilter` threw an exception would silently output `hello` — the most dangerous failure mode, producing incorrect output with no warning.

## v0.6.0 (2026-07-25)

### Minor Changes

- `structure.components` controls where Alloy looks for SSR component source files. Defaults to `components/` when omitted.

  ```yaml
  # alloy.config.yaml
  structure:
    components: "elements"
  ```

  During `alloy serve`, Alloy watches this directory for changes and re-renders pages that use the affected components. Projects that keep component source outside `components/` previously got no SSR invalidation on file changes.

  Alloy's built-in SSR integration is experimental. This config option and its behavior may change in future releases.
- `onFormatRendered` fires once per non-HTML format body after layout rendering with `{ format, content, url, path, frontMatter }`. Return an object with a `content` key to replace the rendered body. The build ignores all other keys in the return value.

  ```javascript
  alloy.hook("onFormatRendered", {}, (payload) => {
    if (payload.format === "json") {
      return { content: JSON.stringify(JSON.parse(payload.content)) };
    }
  });
  ```

  `onPageRendered` skips pages whose `outputs` contains only non-HTML formats. A page with `outputs: ["json"]` routes through `onFormatRendered` instead. Both hooks fire independently when a page declares HTML and non-HTML outputs together.

  Return `null`, `undefined`, or an object without a `content` key to keep the original format body.
- **Breaking:** `onPageRendered` sends a page object `{ html, frontMatter, url, path }` instead of a raw HTML string. Only `html` in the return is applied back — `frontMatter`, `url`, and `path` are read-only context.

  ```javascript
  alloy.hook("onPageRendered", {}, (page) => {
    if (page.frontMatter.layout === "demo") return page;
    page.html = page.html.replace(/<h2/g, '<h2 class="styled"');
    return page;
  });
  ```

  Plugins that conditionally process pages can read `page.frontMatter` to decide whether to transform. Both `Build()` and `BuildIncremental()` send the same payload shape.

  Previously, the hook received a raw HTML string. Plugins that needed to skip certain pages had to embed `<meta>` markers in layout HTML and strip them downstream.
- Plugins declare external file dependencies via `addDependencies` in `onPageRendered` and `onContentTransformed` return values. Alloy tracks a reverse index in the build cache and rebuilds only the pages that declared a dependency when that file changes during `alloy dev`.

  ```javascript
  alloy.hook("onPageRendered", {}, (page) => {
    const result = renderSSR(page.html);
    return {
      html: result,
      addDependencies: [
        "elements/rh-card/rh-card.js",
        "elements/rh-icon/rh-icon.js",
      ],
    };
  });
  ```

  `onFileChanged` hooks return `{ invalidateByDependency: [...] }` to trigger targeted rebuilds via the reverse index, or `{ restart: true }` to restart Node bridge subprocesses before the rebuild. Restart clears Node's ESM module cache so the plugin re-imports fresh component definitions.

  ```javascript
  alloy.hook("onFileChanged", {}, (events) => {
    const changed = events
      .filter(ev => ev.path.startsWith("elements/") && ev.path.endsWith(".js"))
      .map(ev => ev.path);
    if (changed.length > 0) {
      return { invalidateByDependency: changed, restart: true };
    }
  });
  ```

  Dependencies from both hooks accumulate per page per build. Removing a component tag from a page drops that dependency on the next rebuild. Non-array `addDependencies` values produce a warning. Alloy normalizes dependency paths with `filepath.Clean`, so `./data.json` and `data/../data.json` match the canonical `data.json` cache key.

  Previously, changes to files outside `content/` and `layouts/` either triggered no rebuild or forced a full rebuild of every page. A site with 720 pages and an SSR plugin that reads component definitions would rebuild all 720 pages when a single component file changed.
- `alloy dev` and `alloy serve` write a lockfile at `.alloy/server.lock` on startup. If another alloy process is already watching the same project directory, a warning prints to stderr with the conflicting PID, port, mode, and a `kill` command. Startup continues without blocking.

  ```
  warning: another alloy process (PID 4659, alloy serve on port 3003, started 2026-07-14T13:00:00-04:00) is watching this directory
  warning: concurrent instances writing to _site/ will cause missing pages and 404s
  warning: kill the other process with: kill 4659
  ```

  Stale lockfiles from crashed processes (dead PID or corrupt JSON) are removed on the next startup. The lockfile is removed on clean shutdown via signal handler.

  Previously, a backgrounded `alloy serve` and a new `alloy dev` session would silently fight over `_site/`, with `clean: true` full rebuilds wiping incremental output. Pages vanished with no errors in either console.

### Patch Changes

- Free each page's rendered HTML after writing it to disk. Alloy held every page's `RenderedBody`, cached HTML string, and alternate format bodies in memory for the full build lifetime. A 3,000-page site averaging 500KB of output carried ~1.5GB in page bodies. Now only the largest single page sits in memory at once: O(total site HTML) becomes O(largest page).

  `CaptureRenderedContent` (used by `BuildWithContent` tests) snapshots the HTML map before the output writing loop, so release does not affect test infrastructure. Sitemap generation and cache building read page metadata, not rendered bodies.
- Reduce peak memory on large sites. Alloy kept a duplicate of every page's rendered HTML in memory after writing it to disk. A 3,000-page site averaging 500KB of output carried ~1.5GB in the duplicate alone. Production builds and `alloy dev` skip the duplicate.

  Trim the `onBuildComplete` hook payload to `{ pageCount, duration, errors, outputDir }`. Alloy previously piped the full rendered HTML of every page to plugins over IPC on each build. Plugins that need output content can read `_site/` from disk.

## v0.5.0 (2026-07-17)

### Minor Changes

- `onPagesReady` hooks accept a second return shape, `{ addPages: [...] }`, for injecting virtual pages without round-tripping the entire pages array through the plugin bridge.

  ```javascript
  alloy.hook('onPagesReady', { data: ["elements"], pages: false }, function(payload) {
    var newPages = payload.siteData.elements.map(function(el) {
      return {
        path: 'demos/' + el.slug + '.md',
        url: '/demos/' + el.slug + '/',
        frontMatter: { title: el.name, layout: 'default' },
        content: '# ' + el.name
      };
    });
    return { addPages: newPages };
  });
  ```

  With `pages: false`, the plugin receives only `siteData`. Alloy skips serialization of existing pages and appends the `addPages` entries Go-side, cutting the O(N) cost of returning all pages.

  Virtual pages from `addPages` flow through the remaining pipeline: taxonomy collection, content rendering, layout resolution, and output writing. They appear in `taxonomies.*` template variables and count toward `PageCount`.

  The `{ pages: [...] }` return shape still works for plugins that mutate existing pages. The two shapes are mutually exclusive: returning both produces a build error. Returning an unrecognized key (e.g., `{ newPages: [...] }`) now errors instead of silently dropping pages.
- Alloy loads data files from subdirectories of `data/` into nested template namespaces. `data/nav/main.yaml` becomes `site.data.nav.main`. Nesting goes to any depth: `data/api/v2/endpoints.yaml` becomes `site.data.api.v2.endpoints`.

  ```yaml
  # data/nav/main.yaml
  items:
    - label: Home
      url: /
    - label: About
      url: /about/
  ```

  ```liquid
  {% for item in site.data.nav.main.items %}
    <a href="{{ item.url }}">{{ item.label }}</a>
  {% endfor %}
  ```

  Place root-level data files alongside subdirectory namespaces in the same `data/` directory. A file and directory sharing the same stem (`nav.yaml` alongside a `nav/` directory) produces a build error, matching the collision behavior for same-stem files in different formats. Alloy skips empty subdirectories.

  Alloy skipped subdirectories of `data/` without warning in prior releases. Organizing files into folders produced no template output despite the documented "any structure" guidance.
- Go template block shortcodes use Hugo-style `{{% tag "args" %}}...{{% /tag %}}` delimiters. A preprocessor runs after Goldmark and before Go template rendering — it pairs opening and closing tags, extracts quoted arguments, passes inner HTML to the shortcode callback, and replaces the block with the callback's output.

  ```markdown
  {{% callout "warning" %}}
  This is **important** content with [links](/).
  {{% /callout %}}
  ```

  Nesting resolves innermost-first. Same-name nesting (`{{% box %}}{{% box %}}...{{% /box %}}{{% /box %}}`) uses depth tracking. Delimiters inside `<pre>` and `<code>` elements are treated as literal text. Unclosed tags, mismatched names, and callback errors produce build errors.

  Goldmark now treats standalone `{{% tag %}}` lines as block-level nodes, preventing `<p>` wrapping. Inner content between paired tags is Markdown-processed before reaching the preprocessor.

  Previously, Go template block shortcodes always received empty `content` because `goEngine.AddTag` hard-coded it to `""`.
- `onAssetProcess` fires once per asset file with `{path, content}` instead of once per build with directory paths. The returned `content` key replaces the file in the output directory.

  ```javascript
  alloy.hook("onAssetProcess", {}, (asset) => {
    if (asset.path.endsWith('.css')) {
      return { content: minifyCSS(asset.content) };
    }
    return asset;
  });
  ```

  Return `null`, `undefined`, or an object without a `content` key to keep the original file. The build ignores any `path` key you return. Hook errors stop the build.

  Before this change, the hook received `{assetsDir, outputDir}` directory paths and discarded the return value. Plugins that followed the docs were silent no-ops.
- `onConfig` hooks can mutate pipeline config. The return value is applied back to `cfg` for a mutable allowlist: `build.output`, `build.clean`, `structure.content`, `structure.layouts`, `structure.assets`, `structure.static`, `structure.data`, `passthrough`, `plugins.workers`, and `plugins.timeout`.

  ```javascript
  alloy.hook("onConfig", {}, (config) => {
    config.build.output = "dist";
    config.structure.content = "pages";
    return config;
  });
  ```

  Fields outside the allowlist (`title`, `baseURL`, `language`, etc.) are silently ignored. Returning a non-object produces a build error. Multiple `onConfig` hooks from separate plugins chain in priority order — each receives the previous hook's return value.

  Previously the return value was discarded and mutations had no effect.
- `alloy.source(name, fn)` registers a data source handler in Node plugins. Configure `type: "plugin"` in `sources:` to route data acquisition through the handler instead of a REST or GraphQL endpoint.

  ```yaml
  # alloy.config.yaml
  sources:
    blog:
      type: "plugin"
      plugin: "cms-posts"
      cache: 3600
      as: "blog"
  ```

  ```javascript
  // plugins/cms.js
  export const runtime = "node";
  export default function(alloy) {
    alloy.source("cms-posts", async (config) => {
      const resp = await fetch("https://api.example.com/posts");
      return resp.json();
    });
  }
  ```

  Returned data merges into `site.data` under the `as` key (or the source map key when `as` is omitted). Templates access it like any other data source: `site.data.blog.size`, `{% for post in site.data.blog %}`.

  Alloy caches plugin source results to `.alloy/fetch-cache/` using the same TTL and `--refetch` semantics as REST sources. A source handler error aborts the build. Duplicate `alloy.source()` calls for the same name produce a warning; the last registration wins.

  Source calls enforce a 5-second timeout matching `plugins.timeout`. Slow handlers produce a timeout error instead of blocking the build.
- Liquid shortcode arguments resolve variables from the template context. Unquoted arguments like `{% youtube page.videoId %}` look up `page.videoId` in the template context and pass the resolved value to the shortcode callback. Quoted arguments remain literal strings. Dotted paths traverse nested maps: `page.videoId` resolves to the `videoId` key inside the `page` map. Non-string values are converted to strings. When an unquoted argument does not match any context variable, it falls back to its literal token string.

  ```liquid
  {% assign vid = "dQw4w9WgXcQ" %}
  {% youtube vid %}          <!-- resolves vid to "dQw4w9WgXcQ" -->
  {% youtube "hardcoded" %}  <!-- stays literal "hardcoded" -->
  {% youtube page.videoId %} <!-- resolves nested path -->
  ```

  Mixed quoted and unquoted arguments work in the same tag: `{% card "primary" page.size %}` passes `"primary"` as a literal and resolves `page.size` from context.

  Shortcodes returning an empty string now produce no output in Liquid, matching Go template behavior. Previously, empty-returning shortcodes emitted an `<alloy-shortcode>` placeholder element into production HTML.
- Check for newer Alloy releases with `alloy version --check`. Alloy queries the GitHub Releases API and compares the latest tag against the running binary.

  ```
  alloy version --check
  ```

  Set `updateCheck: true` in the config file to receive a one-line notification when `alloy dev` or `alloy serve` starts and a newer version exists. Alloy caches the result for 24 hours at `~/.config/alloy/update-check.json` (respects `XDG_CONFIG_HOME`) and runs the check in the background without blocking server startup. `alloy build` never checks for updates.

  ```yaml
  # alloy.config.yaml
  updateCheck: true
  ```

  Update checking defaults to off. Alloy makes no outbound request unless you opt in via the config or use `--check`.
- `onBeforeValidation` receives `{ outputPaths: [...] }` and runs immediately before conflict detection. Plugins register additional output paths via `addOutputs`, and those paths feed into `DetectConflicts()`.

  ```javascript
  alloy.hook("onBeforeValidation", {}, (payload) => {
    return {
      addOutputs: {
        "sitemap.xml": "plugin:sitemap",
        "robots.txt": "plugin:sitemap"
      }
    };
  });
  ```

  `onAfterValidation` receives `{ outputPaths: [...], cascade: { ...siteData... } }` after conflict detection passes. Cascade mutations merge into site data for templates. The pipeline ignores `outputPaths` changes in the return.

  ```javascript
  alloy.hook("onAfterValidation", {}, (payload) => {
    payload.cascade.buildTimestamp = new Date().toISOString();
    return payload;
  });
  ```

  Both hooks reject unrecognized return keys and type-check `addOutputs`/`cascade` as maps. Omitting a return value is a valid no-op for observation-only use.

  Previously, the pipeline fired both hooks before content discovery with a stub payload and threw away the return values.
- `onPagesReady` virtual pages accept a `dependencies` array of project-root-relative file paths. On incremental rebuilds, Alloy re-renders virtual pages whose dependencies appear in `changedFiles` and skips the rest.

  ```javascript
  alloy.hook('onPagesReady', { pages: false }, function() {
    const demoFiles = glob.sync('elements/*/demo/*.html');
    const pages = demoFiles.map(file => ({
      path: 'demos/' + path.basename(file),
      url: '/demos/' + path.basename(file, '.html') + '/',
      dependencies: [file],
      frontMatter: { layout: 'demo', markdown: false },
      content: fs.readFileSync(file, 'utf-8')
    }));
    return { addPages: pages };
  });
  ```

  - `dependencies: ['a.html', 'b.css']` — re-render when a listed file changes, skip otherwise
  - `dependencies: []` — skip (no local file deps to invalidate)
  - no `dependencies` field — re-render on all incremental rebuilds (pre-#1058 behavior)

  A site with 400 file-derived virtual pages previously re-rendered all 400 per incremental rebuild. Declaring dependencies narrows that to the pages whose source files changed.

### Patch Changes

- Fix batch hooks firing a spurious timeout warning when called with 0 items. The effective timeout was calculated as `timeout * itemCount`, which produced a 0ms timeout that expired instantly. Alloy now skips the hook when there are no payloads to process. This surfaces during incremental rebuilds where scope filtering leaves 0 pages for post-render hooks like `onPageRendered`.
- `onContentLoaded` now applies `html` mutations back to page state via `SetRenderedBody`. Previously only `frontMatter` changes were merged back; `html` mutations were silently dropped.

  ```javascript
  alloy.hook("onContentLoaded", { pages: true, pageFields: ["*"] }, (pages) => {
    for (const page of pages) {
      page.html = page.html + "<footer>Injected</footer>";
    }
    return pages;
  });
  ```

  Both `html` and `frontMatter` mutations work independently or together in the same hook call. The fix applies to both `Build()` and `BuildIncremental()`.
- `onConfig` hooks that set `passthrough[].from` or `passthrough[].to` to an absolute path or a `..` traversal above the project root now produce a build error. The validator rejects `from: "."` (would copy the entire project root into the output directory). `to: "."` and `to: ""` remain valid, meaning "root of the output directory." Error messages include the zero-based array index and field name (e.g. `passthrough[2].from`).

  Passthrough path validation runs before the config is applied, so a bad passthrough entry cannot half-mutate `build.output` or `structure.*` fields.

  Previously, a plugin could set `passthrough[].from` to `/etc/shadow` to exfiltrate files into the output directory, or `passthrough[].to` to `../../evil` to write files outside it.
- `onConfig` hooks that set `build.output` or any `structure.*` field to an absolute path, a `..` traversal above the project root, `.`, or an empty string now produce a build error. Valid relative paths with embedded `..` segments that resolve within the project (e.g. `subdir/../dist`) are accepted and cleaned before use. On Windows, reserved device names (`NUL`, `CON`) and volume-relative paths (`C:..`) are also rejected via `filepath.IsLocal`.

  All path fields are validated before any are applied to the config, so a validation failure on one field cannot leave the config partially mutated.

  Previously, a plugin could set `structure.content = "/etc"` or `build.output = "../../evil"` via `onConfig` and the values flowed through `resolveDir` unchecked. With `clean: true` (the default), `CleanOutputDir` would run `os.RemoveAll` on directories outside the project tree.
- Fix omitted `pages` scope defaulting to "all pages" instead of "none". Hooks registered with `{}` or `{data: ["elements"]}` produced a spurious validation warning on pageless events like `onConfig` and `onBuildComplete`. Batch hooks also serialized all pages when the plugin had not requested page data. Plugins that want pages must declare `pages: true`.
- Plugin hooks that exceed their timeout no longer cause a panic during build teardown. `Close()` waits for any in-flight hook, filter, or shortcode call to finish before releasing the QuickJS runtime.

  Previously, a timed-out plugin hook could trigger an `out of bounds memory access` panic at the end of `Build()` because the runtime was freed while the hook was still executing.
- Fix Node bridge protocol corruption when a plugin or its dependencies call `process.stdout.write()`. The bridge captures the real `process.stdout.write` at startup and redirects subsequent stdout writes to stderr. `sendMessage` retains the only reference to real stdout, so plugin code and npm dependencies cannot inject bytes into the JSON-RPC channel.

  When non-frame bytes reach the Go frame reader (e.g., a child process inheriting stdout), the error message includes a bounded snippet of the offending output and points to stdout pollution as the cause. Replaces the generic "missing Content-Length header" message.
- Fix `alloy dev` skipping virtual pages from `onPagesReady` plugins on incremental rebuilds. Alloy tracks virtual page paths across rebuilds, so plugin-generated pages (demos, API docs, CMS-driven content) re-render when source files change instead of serving stale content.

## v0.4.2 (2026-07-11)

- Fix codeblock render hook over-escaping `"` and `'` to `&#34;` and `&#39;` in `markup.inner`, breaking shiki and other downstream highlighters that don't decode quote entities. Codeblock inner content is element content (inside `<alloy-code>…</alloy-code>`), where only `&`, `<`, and `>` need escaping — quote characters are safe and must pass through as literal characters. The `markup.language` field continues to use full HTML attribute escaping since it lands in a `lang="…"` attribute.

## v0.4.1 (2026-07-11)

- Fix raw HTML blocks inside blockquotes and tables rendering as live markup when blockquote or table render hooks are active. Alloy entity-encodes `<script>`, `<div>`, and other HTML blocks before the hook template runs. Inline formatting like bold and emphasis renders normally.
- Fix render hook templates receiving unescaped HTML in context fields. Alloy HTML-escapes all `markup.*` string values before the hook template runs, covering codeblock, link, image, and heading hooks. A `<script>` tag inside a fenced code block, an `&` in a link URL, `"` in image alt text, or `<beta>` in a heading display as code text instead of executing or rendering as HTML.

  Heading `markup.inner` preserves goldmark's own formatting (`<strong>`, `<em>`) while escaping user-supplied raw HTML. Heading `markup.id` is escaped unconditionally, covering both the auto-generated slug path and the `{id="..."}` attribute override which can contain raw `&`, `<`, and `"`.

## v0.4.0 (2026-07-11)

### Minor Changes

- Markdown block elements now support `{.class #id key=value}` attribute syntax beyond headings. Fenced code blocks accept attributes on the opening fence line, while blockquotes and tables accept them on the trailing line.

  ````markdown
  ```go {.highlight #example}
  fmt.Println("hello")
  ```

  > This is important
  {.callout}

  | Name  | Role     |
  | ----- | -------- |
  | Alice | Engineer |
  {.striped}
  ````

  Attributes are available in render hooks via `markup.attributes` for all block element types — headings, fenced code blocks, blockquotes, and tables. When no attributes are present, `markup.attributes` is an empty map.

  ```liquid
  <!-- layouts/render-codeblock.liquid -->
  <pre class="{{ markup.attributes.class }}" data-lang="{{ markup.language }}">{{ markup.inner }}</pre>
  ```

  Block-level attributes are automatically enabled when `autoHeadingID` is true (the default). No additional configuration is needed.
- Add `include` function to the Go template engine, providing parity with Liquid's `{% include %}` for cross-file template inclusion.

  ```gotemplate
  {{ include "partials/header" }}
  {{ include "partials/card" (dict "item" . "compact" true) }}
  {{ $nav := include "partials/nav" }}
  ```

  Includes resolve from the layouts directory (`.html` extension, then raw name), support nested calls, and default to the current context when no argument is given.
- Add `limit` array filter that returns the first N elements, giving Go templates parity with Liquid.

  Go template:

  ```gotemplate
  {{ range limit .collections.blog 5 }}
    <h2>{{ .data.title }}</h2>
  {{ end }}
  ```

  Liquid:

  ```liquid
  {% comment %} limit filter — assign first, then loop {% endcomment %}
  {% assign recent = collections.blog | limit: 5 %}
  {% for post in recent %}
    <h2>{{ post.data.title }}</h2>
  {% endfor %}

  {% comment %} limit: is also a built-in parameter of the for tag {% endcomment %}
  {% for post in collections.blog limit: 5 %}
    <h2>{{ post.data.title }}</h2>
  {% endfor %}
  ```
- Liquid layout resolution now falls back to bare extensions when `.liquid` files are missing. For each candidate in the lookup chain, the Liquid engine tries `.liquid` first then the bare extension (e.g., `default.html`, `single.json`) and parses the result as Liquid.

  This applies to standard page layouts, output format layouts (`single.json.liquid` → `single.json`), taxonomy layouts, and parent layouts in layout chains.

  Layout names with a recognized extension (e.g., `layout: "base.html"`, `layout: "feed.xml"`) are now used as literal filenames — no engine extension is appended. Bare names without an extension (e.g., `layout: "base"`) get the `.liquid` → `.html` fallback.
- **Breaking:** Remove automatic filename-based layout matching from layout resolution. Previously, `content/docs/getting-started.md` would automatically match `layouts/getting-started.liquid` — creating ambiguity when multiple content directories had pages with the same filename.

  Layouts are now resolved via three mechanisms only:

  1. Explicit `layout:` in front matter or `_data.yaml` cascade
  2. Date-based convention (`post.liquid` for section children, `<section>.liquid` for index pages)
  3. `default.liquid` fallback

  If you relied on filename matching, add an explicit `layout:` to your front matter or `_data.yaml`:

  ```yaml
  # content/docs/getting-started.md
  ---
  layout: "getting-started"
  ---
  ```

  ```yaml
  # content/docs/_data.yaml — applies to all pages in docs/
  layout: "docs-page"
  ```
- The `permalinks:` key in `alloy.config.yaml` has been removed. Permalink patterns are now set exclusively via `_data.yaml` cascade files in each section directory. Existing config files that still contain a `permalinks:` key will load without error — the key is silently ignored.

  Before (no longer supported):

  ```yaml
  # alloy.config.yaml
  permalinks:
    blog: "/:year/:month/:slug/"
  ```

  After:

  ```yaml
  # content/blog/_data.yaml
  permalink: "/:year/:month/:slug/"
  ```
- Render hook templates now receive richer context for links and headings.

  Link hooks receive `markup.title` from the Markdown link title syntax `[text](url "title")`.

  ```liquid
  <a href="{{ markup.destination }}" title="{{ markup.title }}">{{ markup.text }}</a>
  ```

  Heading hooks receive `markup.inner` as rendered HTML (preserving inline formatting like `<strong>`), `markup.text` as plain text, and `markup.attributes` as a map of goldmark attributes from `{.class #id key=value}` syntax. `markup.id` uses the explicit `{#custom-id}` attribute when present, falling back to the auto-generated slug.

  ```liquid
  <h{{ markup.level }} id="{{ markup.id }}" class="{{ markup.attributes.class }}">
    {{ markup.inner }}
  </h{{ markup.level }}>
  ```
- Sitemap generation can now be disabled site-wide with `sitemap: false` in the config file. When omitted, sitemaps are generated by default.

  ```yaml
  # alloy.config.yaml
  sitemap: false
  ```
- Front matter permalinks can now use full template syntax with `{{ }}` expressions. When a permalink contains `{{`, it is rendered through the configured template engine (Liquid or Go templates) with a `page.*` context containing all front matter fields, date, slug, summary, and collection.

  ```yaml
  # content/blog/hello.md
  ---
  title: Hello World
  slug: hello-world
  lang: en
  permalink: "/{{ page.lang }}/{{ page.slug }}/"
  ---
  ```

  ```yaml
  # Go template engine (templates.engine: "gotemplate")
  ---
  permalink: "/posts/{{ .page.title | slugify }}/"
  ---
  ```

  Template and token syntax are separate modes. When `{{` is detected, token syntax (`:year`, `:slug`) is not resolved — the entire string is a template expression. A template permalink that renders to an empty or whitespace-only string is a fatal build error, distinct from `permalink: false` which is an intentional opt-out.

  Pagination template permalinks now respect the configured engine. Previously, `engine: "gotemplate"` pagination pages fell back to Liquid for permalink rendering.
- TOC generation can now be disabled site-wide with `content.markdown.toc: false` in the config file. When omitted, `page.toc` is populated for all Markdown pages by default.

  ```yaml
  # alloy.config.yaml
  content:
    markdown:
      toc: false
  ```
- Format layouts (JSON, XML, etc.) now follow the same predictable lookup order as HTML layouts. The format name is inserted before the template extension, so a single bare layout name drives all output formats.

  The `layout` front-matter value must be a bare name with no extension:

  ```yaml
  layout: article        # correct — resolves to article.json.liquid, article.xml.liquid, etc.
  # layout: article.liquid  # build error — extension-bearing names cannot be used with format outputs
  outputs: [html, json]
  ```

  Using an extension-bearing layout name (e.g., `article.liquid`, `feed.xml`) with format outputs is now a build error. The error message tells you what to fix:

  > extension-bearing layout "article.liquid" cannot be used with format outputs; use `layout: article` instead

  ### With `layout` set in front matter

  Alloy looks for the named layout with the format infixed. For `layout: article` with JSON output:

  1. `layouts/article.json.liquid`
  2. `layouts/article.json` (bare-extension fallback)

  If neither exists, the build errors with the layout name, page, and format.

  ### Without `layout` in front matter

  Alloy walks the auto candidate chain. For a blog post with JSON output:

  1. `layouts/post.json.liquid` — date-based section child
  2. `layouts/post.json` — bare-extension fallback
  3. `layouts/my-post.json.liquid` — matches the content filename
  4. `layouts/my-post.json` — bare-extension fallback
  5. `layouts/default.json.liquid` — final fallback
  6. `layouts/default.json` — bare-extension fallback

  Each candidate tries `.format.liquid` first, then the bare format extension. Higher-priority candidates (including their bare fallback) are checked before lower-priority ones.

  Cascade layouts from `_data.yaml` also apply to format outputs, with front-matter taking priority as expected.

### Patch Changes

- Accept `"go"` as an alias for `"gotemplate"` in the `templates.engine` config field, and reject unknown engine values with a clear error instead of silently falling through to Liquid.
- Remove the extensionless (raw name) fallback from partial/include resolution in both template engines. Previously, `{% include "widget" %}` and `{{ include "widget" }}` would try `widget.liquid`, `widget.html`, and then `widget` (no extension) as a final fallback. A template file without an extension has no clear use case and is almost certainly a mistake.

  Both engines now try only recognized extensions:
  - **Liquid:** `widget.liquid`, then `widget.html`
  - **Go templates:** `widget.html` only

  Sites relying on extensionless template files will see a build error referencing the partial name.
- Fix Go template engine format layouts resolving to `name.format.html` (e.g., `default.json.html`) instead of the correct bare format extension (`default.json`, `feed.xml`). The format extension is now used directly as the file extension, so `layouts/feed.xml` renders XML output and `layouts/api.json` renders JSON output without an `.html` suffix.
- Fix language-specific `_data.yaml` permalink patterns being ignored in multi-language builds. A `permalink` set in `content/es/blog/_data.yaml` now correctly applies to pages in `content/es/blog/`, instead of falling back to the default path-based URL.
- Tighten `{% inline %}` tag validation. Paths must now start with `./` or `../` — bare paths like `{% inline "diagram.svg" %}` are rejected; use `{% inline "./diagram.svg" %}` instead. Only text-based extensions are accepted: `.svg`, `.html`, `.htm`, `.txt`, `.css`, `.js`, `.json`, `.xml`, `.toml`, `.yaml`, `.yml`, `.md`. Other file types produce a clear error, and binary types like `.png` suggest using `<img>` instead.
- Fix nested `_data.yaml` permalink patterns being silently ignored. Previously, only top-level section patterns were applied — a `content/blog/posts/_data.yaml` with `permalink: "/blog/:year/:month/:slug/"` had no effect. Permalink resolution now uses the nearest `_data.yaml` in the directory tree, so subdirectories can override their parent's URL pattern.

  ```yaml
  # content/blog/_data.yaml — simple slugs for static pages
  permalink: "/blog/:slug/"

  # content/blog/posts/_data.yaml — date-based URLs for posts
  permalink: "/blog/:year/:month/:slug/"
  ```

  A page at `content/blog/posts/first-post.md` now correctly resolves to `/blog/2026/04/first-post/` instead of falling back to the parent's `/blog/first-post/`.
- Remove the broken `fingerprint` template filter. It hashed the path string instead of file contents and emitted no renamed file, so fingerprinted URLs would 404. Use `cachebust` for query-string cache busting or a plugin for filename-rewriting fingerprinting.
- Remove dead `ResolveForSection` function from the permalink package. After issue #910 wired all permalink resolution through `ResolveFromCascade`, `ResolveForSection` had zero production call sites. Its flat `map[string]string` section→pattern lookup silently dropped nested `_data.yaml` permalink patterns — all coverage has been ported to `ResolveFromCascade` tests.
- `absolute_url` now prepends the site's configured `baseURL` automatically when no explicit argument is passed. The `url` filter prepends the path portion of `baseURL` to relative paths.

## v0.3.1 (2026-06-27)

### Patch Changes

- Make the plugins directory configurable via `structure.plugins` in the config file and `--plugins` flag in `alloy init`. Previously, the plugins directory was hardcoded to `plugins/` while all other managed directories were configurable. Also fixes plugin file changes not being detected by the dev server watcher, and a bug where nested plugin paths (e.g. `tools/plugins`) broke Node runtime project root derivation.

## v0.3.0 (2026-06-27)

### Minor Changes

- Custom elements (HTML tags with hyphens like `<alloy-code>`, `<wa-tab-group>`) are now treated as block-level HTML in Goldmark. Content inside is preserved verbatim — no markdown processing, no smart quotes, no `<p>` wrapping — and blank lines do not terminate the block.

  Configurable via `content.markdown.goldmark.customElements` (default: `true`).

  ```yaml
  # alloy.config.yaml
  content:
    markdown:
      goldmark:
        customElements: true     # treat custom elements as block-level HTML (default: true)
  ```

  ```markdown
  <!-- content/example.md -->
  <wa-tab-group>
  <wa-tab panel="one">Tab 1</wa-tab>

  <wa-tab-panel name="one">
  Panel content with "quotes" and blank lines — all preserved verbatim.
  </wa-tab-panel>
  </wa-tab-group>
  ```

### Patch Changes

- Fix Liquid delimiters in code blocks being interpreted as template syntax when render hooks replace the default `<code>` element. Delimiters are now entity-encoded in `markup.inner` before reaching the hook template.
- Fix `alloy dev` not rebuilding pages when layout partials change. Editing files like `layouts/partials/header.liquid` now correctly triggers a full rebuild instead of silently skipping all pages.
- Fix spurious warnings during `alloy dev` and `alloy serve` when atomic-write editors create temp files that vanish before the debounced watcher copy runs. Transient `os.ErrNotExist` errors are now silently skipped.

## v0.2.0 (2026-06-25)

### Minor Changes

- Sections listed in the `collections:` config now declare collection membership without requiring date-token permalink patterns. Non-blog sections like releases or changelogs can participate in `collections.*` pagination and template loops.

  ```yaml
  # alloy.config.yaml
  collections:
    releases:             # declares releases/ as a collection — no date tokens needed
      sortBy: date
      order: desc
  ```

  ```yaml
  # content/releases/_data.yaml
  permalink: "/releases/:title/"
  ```

  ```liquid
  {% for release in collections.releases %}
    <a href="{{ release.url }}">{{ release.title }}</a>
  {% endfor %}
  ```

### Patch Changes

- Fix race conditions in concurrent plugin hook execution and runtime initialization.

## v0.1.1 (2026-06-24)

### Patch Changes

- Reduce internal memory footprint by removing unused cascade data layers.

## v0.1.0 (2026-06-23)

### Minor Changes

Initial release of Alloy — a fast, extensible static site generator written in Go.

- **Config**: Customize your project structure, build output, content formats, and plugin settings in YAML, TOML, or JSON

  ```yaml
  title: "My Site"
  baseURL: "https://example.com"
  structure:
    content: "src/content"
    layouts: "src/layouts"
  templates:
    engine: "liquid"
  ```

- **Content**: Write pages in Markdown or plain HTML with YAML frontmatter

- **Data**: Load YAML, JSON, and CSV data files — available globally in templates as `site.data`

  ```yaml
  data:
    files:
      authors: "data/authors.json"
  ```

- **Cascade**: Inherit layout, metadata, and configuration down the directory tree via `_data.yaml` files with deep merge

- **Permalinks**: Control output URLs per-collection with token-based patterns

  ```yaml
  permalinks:
    blog: "/:year/:month/:slug/"
  ```

- **Collections**: Group content and generate taxonomy pages

  ```yaml
  taxonomies:
    tags:
      permalink: "/tags/:slug/"
  collections:
    blog:
      sortBy: "date"
      order: "desc"
  ```

- **Templates**: Liquid and Go `html/template` engines with shortcodes, filters, and composable layouts

- **Output**: Generate sitemaps, feeds, and multiple output formats per page

- **Assets**: Process assets through the build pipeline with built-in cache-busting support

- **Static**: Copy static files with passthrough mappings and glob-based exclude patterns

  ```yaml
  passthrough:
    - from: "node_modules/@rhds/elements"
      to: "assets/vendor/rhds"
      exclude: ["*.map"]
  ```

- **Pagination**: Paginate collections with configurable page size and custom permalink patterns

- **i18n**: Build multilingual sites with per-language content directories, URL prefixing, and translation strings

  ```yaml
  languages:
    en:
      title: "English Site"
      root: true
    fr:
      title: "Site Français"
  ```

- **Pipeline**: Incremental rebuilds that only reprocess changed files

- **Plugins (QuickJS)**: Drop a JS file in `plugins/` for in-process filters, hooks, and shortcodes — no Node.js required

  ```js
  export default function(alloy) {
      alloy.shortcode("greeting", (args) => {
          return `<p>Hello, ${args[0]}!</p>`;
      });
  }
  ```

- **Plugins (WASM)**: Compile filters from Rust, TinyGo, or AssemblyScript for near-native performance

- **Plugins (Node)**: Opt into a full Node.js subprocess runtime for plugins that need npm packages or filesystem access

- **Hooks**: React to build lifecycle events and inject virtual pages

  ```js
  alloy.hook("onContentLoaded", { pages: true }, (pages) => {
      // inject virtual pages, transform content, etc.
  });
  ```

- **CLI**: `alloy build`, `alloy dev` (development server with file watcher and live reload), `alloy serve`, `alloy init`, and `alloy version`
