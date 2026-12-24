---
layout: doc
title: Filters
nav_weight: 30
description: "Reference for Alloy's 50+ built-in template filters covering strings, dates, arrays, URLs, math, and content processing."
---

Filters transform values in template expressions. Alloy ships with 50+ built-in filters covering strings, dates, arrays, URLs, math, and content processing.

```liquid
{{ page.title | upcase }}
{{ page.date | date: "%B %d, %Y" }}
{{ collections.blog | sort: "title" | first }}
```

Filters chain left to right. Each filter receives the output of the previous expression as its input.

A filter that Alloy doesn't know, such as a typo, fails the build. The error names the file and the line, in a partial too:

```text
Error: rendering layout /site/layouts/default.liquid: liquid render error in /site/layouts/default.liquid: Liquid error: undefined filter upcse
  file:   layouts/partials/card.liquid:1
  page:   content/index.md
  markup: <h2>{{ title | upcse }}</h2>
```

## String filters

{% raw %}
| Filter | Description | Example |
|---|---|---|
| `upcase` | Convert to uppercase | `{{ "hello" \| upcase }}` --> `HELLO` |
| `downcase` | Convert to lowercase | `{{ "HELLO" \| downcase }}` --> `hello` |
| `capitalize` | Capitalize first character | `{{ "hello world" \| capitalize }}` --> `Hello world` |
| `slugify` | URL-safe slug | `{{ "My Blog Post!" \| slugify }}` --> `my-blog-post` |
| `truncate` | Truncate to character count | `{{ page.summary \| truncate: 100 }}` |
| `truncatewords` | Truncate to word count | `{{ page.summary \| truncatewords: 20 }}` |
| `strip_html` | Remove all HTML tags | `{{ page.summary \| strip_html }}` |
| `escape` | HTML-escape special characters. See [Output escaping](/templates/#output-escaping) | `{{ page.title \| escape }}` |
| `replace` | Replace all occurrences | `{{ page.title \| replace: " ", "-" }}` |
| `replace_first` | Replace first occurrence | `{{ "aabbcc" \| replace_first: "a", "x" }}` --> `xabbcc` |
| `split` | Split string into array | `{{ "a,b,c" \| split: "," }}` |
| `join` | Join array into string, with a space when no separator is given | `{{ page.tags \| join: ", " }}` |
| `strip` | Remove leading/trailing whitespace | `{{ " hello " \| strip }}` --> `hello` |
| `append` | Append a string | `{{ page.slug \| append: ".html" }}` |
| `prepend` | Prepend a string | `{{ page.slug \| prepend: "/blog/" }}` |
| `newline_to_br` | Convert newlines to `&lt;br&gt;` | `{{ page.bio \| newline_to_br }}` |
| `contains` | Check if string contains substring | `{{ page.title \| contains: "Guide" }}` --> `true` |
{% endraw %}

### slugify

The `slugify` filter converts any string to a URL-safe slug by lowercasing, replacing spaces with hyphens, and stripping non-alphanumeric characters:

```liquid
{{ "My First Blog Post!" | slugify }}
<!-- Output: my-first-blog-post -->

<a href="/tags/{{ tag | slugify }}/">{{ tag }}</a>
```

## Date filter

The `date` filter formats dates with Ruby's `strftime` directives, as Shopify Liquid does. It needs a format:

```liquid
{{ page.date | date: "%B %d, %Y" }}
<!-- Output: April 10, 2026 -->

{{ page.date | date: "%Y-%m-%d" }}
<!-- Output: 2026-04-10 -->

<time datetime="{{ page.date | date: '%Y-%m-%dT%H:%M:%S%z' }}">
  {{ page.date | date: "%A, %B %e, %Y" }}
</time>
```

It accepts a date from front matter or a string such as `2026-04-10` or `2026-04-10 14:30:00`, and shows it in the site's [`timezone`](/configuration/#timezone). `date` with no format fails the build:

```text
Error: template rendering: liquid render error in index.html: Liquid error: wrong number of arguments (given 1, expected 2)
```

**Common directives:**

| Directive | Output | Example |
|---|---|---|
| `%Y` | 4-digit year | `2026` |
| `%m` | 2-digit month | `04` |
| `%d` | 2-digit day | `10` |
| `%B` | Full month name | `April` |
| `%b` | Abbreviated month | `Apr` |
| `%A` | Full weekday name | `Friday` |
| `%H` | Hour (24h) | `14` |
| `%M` | Minute | `30` |
| `%S` | Second | `00` |
| `%z` | Timezone offset | `+0000` |

Ruby's flags work too. For April 5 at 14:30, `%-d` drops the leading zero (`5`, where `%d` gives `05`), `%^B` upper-cases (`APRIL`), and `%P` gives `pm`.

## Array filters

Array filters operate on collections, taxonomy groups, and any list data.

{% raw %}
| Filter | Description | Example |
|---|---|---|
| `sort` | Sort by a key | `{{ collections.blog \| sort: "title" }}` |
| `reverse` | Reverse order | `{{ collections.blog \| reverse }}` |
| `first` | First item | `{{ collections.blog \| first }}` |
| `last` | Last item | `{{ collections.blog \| last }}` |
| `limit` | First N items | `{{ collections.blog \| limit: 5 }}` |
| `size` | Count items | `{{ collections.blog \| size }}` |
| `map` | Extract a single field | `{{ collections.blog \| map: "title" }}` |
| `uniq` | Remove duplicates | `{{ page.tags \| uniq }}` |
| `compact` | Remove nil values | `{{ pages \| compact }}` |
| `concat` | Concatenate two arrays | `{{ collections.blog \| concat: collections.docs }}` |
| `flatten` | Flatten nested arrays one level | `{{ nested_lists \| flatten }}` |
{% endraw %}

### where

The `where` filter selects items from an array where a field matches a value:

```liquid
{% assign featured = collections.blog | where: "featured", true %}
{% for post in featured %}
  <h2><a href="{{ post.url }}">{{ post.title }}</a></h2>
{% endfor %}

{% assign js_posts = collections.blog | where: "tags", "javascript" %}
```

### limit

The `limit` filter returns the first N items from an array. It's the filter form of Liquid's `{% for ... limit: N %}` loop clause:

{% raw %}
```liquid
<h2>Recent posts</h2>
{% assign recent = collections.blog | limit: 5 %}
{% for post in recent %}
  <a href="{{ post.url }}">{{ post.title }}</a>
{% endfor %}
```

Liquid's `{% for ... limit: 5 %}` clause still works -- the `limit` filter is an alternative that's useful in `assign` chains or when composing filters:

```liquid
{% assign top3 = collections.blog | sort: "date" | reverse | limit: 3 %}
```
{% endraw %}

`limit` clamps to array bounds -- `limit: 100` on a 3-item array returns all 3 items. A negative or zero argument returns an empty array. Calling `limit` with no argument returns the array unchanged.

### sort

The `sort` filter is numeric-aware. Numbers are compared as numbers rather than as strings:

```liquid
{% assign sorted_nav = taxonomies.tags.foundations | sort: "order" %}
{% for page in sorted_nav %}
  <a href="{{ page.url }}">{{ page.title }}</a>
{% endfor %}
```

With front matter `order: 1`, `order: 2`, `order: 10`, `order: 20`, the sort produces `1, 2, 10, 20` -- not `1, 10, 2, 20` as a naive string sort would.

**Sort rules:**
- Numbers come first, smallest first: integers and floats, including negatives and fractions (`-3`, `1.5`, `10`), and strings of digits only, however long (`"10"`)
- A string with a sign, a dot or any other character (`"-1"`, `"1.5"`, `"1a"`) isn't a number. It sorts as text, after every number
- Numbers compare by their exact value, however large, integers and floats alike: `9007199254740992` and `9007199254740992.0` are equal, and `9007199254740993` comes after both
- An unquoted front matter integer past 18446744073709551615 (2^64 − 1) is read as a float whenever it can be (up to roughly 1.8 × 10^308), which keeps only about 16 significant digits before any sorting: `18446744073709551616` and `18446744073709551617` become the same float and compare as equal. One too large to read as a float stays a string of digits and sorts by every digit. Quote such numbers (`"18446744073709551617"`) to sort by every digit
- `-.inf` comes before every other number and `.inf` after them. `.nan` comes after every other number, before text
- Everything else sorts as text, in byte order (`"B"` before `"a"`)
- Nil or missing values sort to the end

So `order: 2`, `order: "10"` and `order: "1a"` sort as `2, 10, 1a`, in whatever order the items come.

### group_by

The `group_by` filter groups items by a shared field value:

```liquid
{% assign by_year = collections.blog | group_by: "year" %}
{% for group in by_year %}
  <h2>{{ group.name }}</h2>
  {% for post in group.items %}
    <a href="{{ post.url }}">{{ post.title }}</a>
  {% endfor %}
{% endfor %}
```

### map

The `map` filter extracts a single field from every item in an array:

```liquid
{{ collections.blog | map: "title" | join: ", " }}
<!-- Output: First Post, Second Post, Third Post -->
```

## Set operation filters

{% raw %}
| Filter | Description | Example |
|---|---|---|
| `intersect` | Items in both arrays | `{{ page.tags \| intersect: featured_tags }}` |
| `union` | Items in either array (deduplicated) | `{{ page.tags \| union: default_tags }}` |
| `complement` | Items in first array but not second | `{{ all_tags \| complement: hidden_tags }}` |
{% endraw %}

## URL filters

{% raw %}
| Filter | Description | Example |
|---|---|---|
| `url` | Resolve path relative to baseURL path prefix | `{{ "css/main.css" \| url }}` --> `/blog/css/main.css` |
| `absolute_url` | Prepend full baseURL to a path | `{{ page.url \| absolute_url }}` --> `https://example.com/page/` |
| `url_encode` | Percent-encode a string | `{{ page.title \| url_encode }}` |
| `url_decode` | Decode a percent-encoded string | `{{ encoded \| url_decode }}` |
{% endraw %}

```liquid
<link rel="stylesheet" href="{{ 'css/main.css' | url }}">
<link rel="canonical" href="{{ page.url | absolute_url }}">
```

Both filters use the site's configured `baseURL` automatically. `url` prepends the path portion (e.g., `/blog` from `https://example.com/blog`). `absolute_url` prepends the full base URL. An explicit argument to `absolute_url` overrides the configured base. Inputs that already start with `http://` or `https://` pass through untouched.

## Math filters

{% raw %}
| Filter | Description | Example |
|---|---|---|
| `plus` | Add | `{{ 5 \| plus: 3 }}` --> `8` |
| `minus` | Subtract | `{{ 10 \| minus: 3 }}` --> `7` |
| `times` | Multiply | `{{ 4 \| times: 3 }}` --> `12` |
| `divided_by` | Divide | `{{ 10 \| divided_by: 3 }}` --> `3` |
| `modulo` | Remainder | `{{ 10 \| modulo: 3 }}` --> `1` |
| `ceil` | Round up | `{{ 4.2 \| ceil }}` --> `5` |
| `floor` | Round down | `{{ 4.8 \| floor }}` --> `4` |
| `round` | Round to nearest | `{{ 4.5 \| round }}` --> `5` |
| `abs` | Absolute value | `{{ -5 \| abs }}` --> `5` |
{% endraw %}

## Content filters

### markdownify

Renders a Markdown string to HTML using the same goldmark configuration as the main content renderer:

```liquid
{{ page.description | markdownify }}
```

This is useful for rendering Markdown in front matter fields or data file values. The filter uses the site's `content.markdown` settings (unsafe mode, typographer, heading IDs) but does not run template tag protection -- it processes already-rendered values.

```yaml
# data/features.yaml
- title: Core Engine
  description: "Built on **Go** for speed and `goldmark` for Markdown."
```

```liquid
{% for feature in site.data.features %}
  <div class="feature">
    <h3>{{ feature.title }}</h3>
    {{ feature.description | markdownify }}
  </div>
{% endfor %}
```

## Regex filters

{% raw %}
| Filter | Description | Example |
|---|---|---|
| `findRE` | Find regex matches | `{{ page.content \| findRE: "&lt;h2&gt;(.*?)&lt;/h2&gt;" }}` |
| `replaceRE` | Regex replace | `{{ page.title \| replaceRE: "[^a-z]", "" }}` |
{% endraw %}

## Data filters

{% raw %}
| Filter | Description | Example |
|---|---|---|
| `json` | Serialize value to JSON. An optional argument indents the output | `{{ site.data.config \| json }}`, `{{ site.data.config \| json: 2 }}` |
| `default` | Fallback value if nil or empty | `{{ page.author \| default: "Anonymous" }}` |
{% endraw %}

### json

With no argument, `json` prints the value on one line. An argument indents it, following the rules of the `space` argument of JavaScript's `JSON.stringify`:

- **A number** is that many spaces. It's cut toward zero (`2.9` is 2) and capped at 10. A number below 1 means no indent.
- **A string** is used as the indent, cut to its first 10 characters. `""` means no indent. Use only spaces or tabs: any other character is inserted as written, so `json: "--"` prints `--"home": "/"`, which isn't valid JSON.
- **Anything else** is ignored.

```liquid
<pre>{{ site.data.nav | json: 2 }}</pre>
```

```html
<pre>{
  "home": "/",
  "products": "/products/"
}</pre>
```

Line breaks only show inside `<pre>` or in a non-HTML output format. Data file objects keep their file order at every level, and `<`, `>` and `&` inside strings stay escaped as `\u003c`, `\u003e` and `\u0026`.

```liquid
<script type="application/ld+json">
  {{ page | json }}
</script>

<p>By {{ page.author | default: "Staff Writer" }}</p>
```

## Asset filters

### cachebust

Content-based cache busting. Reads the file, computes a SHA-256 hash of its contents, and appends the hash as a query parameter:

```liquid
<link rel="stylesheet" href="{{ 'css/main.css' | cachebust }}">
<!-- Output: /css/main.css?h=abc123def456 -->
```

The filter resolves paths against source directories in order: `static/` -> `assets/` -> `content/` (for co-located assets). File not found degrades gracefully -- returns the path without a hash.

### get_hash

Returns the hash digest of a file's contents. Resolves paths the same way as `cachebust`:

```liquid
{{ 'css/main.css' | get_hash }}
<!-- Output: base64-encoded SHA-256 digest -->

{{ 'css/main.css' | get_hash: 384 }}
<!-- SHA-384 instead of SHA-256 (also accepts 512) -->

{{ 'css/main.css' | get_hash: 256, false }}
<!-- hex-encoded instead of base64 -->
```

Useful for Subresource Integrity attributes: `integrity="sha256-{{ 'js/app.js' | get_hash }}"`.

## Building feeds with filters

RSS and Atom feed templates combine `escape` (XML entities are a subset of HTML escaping), the `date` filter with an RFC 822 format string, and `absolute_url`:

```liquid
<!-- layouts/feed.xml.liquid -->
{% for post in collections.blog %}
<item>
  <title>{{ post.title | escape }}</title>
  <pubDate>{{ post.date | date: "%a, %d %b %Y %H:%M:%S %z" }}</pubDate>
  <link>{{ post.url | absolute_url }}</link>
</item>
{% endfor %}
```

See [Output Formats](/templates/output-formats/) for the full feed setup.

## Standard Liquid filters

Alloy is built on a full Liquid implementation, so the standard Shopify Liquid filters are also available even though they are not part of Alloy's built-in set:

`slice`, `sort_natural`, `at_least`, `at_most`, `remove`, `remove_first`, `remove_last`, `replace_last`, `lstrip`, `rstrip`, `strip_newlines`, `escape_once`, `reject`, `has`, `find`, `find_index`, `sum`, `base64_encode`, `base64_decode`, `base64_url_safe_encode`, `base64_url_safe_decode`

## Custom filters via plugins

Register custom filters from a [plugin](/plugins/). Plugin filters work in layouts, content templates, and partials.

**JS plugin (Tier 2 -- in-process):**

```javascript
// plugins/word-count.js
export default function(alloy) {
  alloy.filter("wordCount", (content) => {
    return content.split(/\s+/).filter(w => w.length > 0).length;
  });
}
```

```liquid
<p>{{ page.content | wordCount }} words</p>
```

**WASM plugin (Tier 2 -- compiled, fastest):**

Compile a filter to `.wasm` from Rust, TinyGo, or AssemblyScript for maximum performance on filters called thousands of times per build.

**Node plugin (Tier 3 -- full Node.js access):**

```javascript
// plugins/reading-time.js
export const runtime = "node";
export default function(alloy) {
  alloy.filter("readingTime", (content) => {
    const words = content.split(/\s+/).length;
    return Math.ceil(words / 200);
  });
}
```

If two plugins register the same filter name, the last one loaded wins. Alloy logs a warning:

```
[alloy] WARN Filter "slugify" registered by plugins/custom-slugify.wasm
        overwrites built-in filter "slugify"
```

Load order: built-in filters first, then Tier 2 plugins (`.js` and `.wasm` alphabetically), then Tier 3 Node plugins.
