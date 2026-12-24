---
type: minor
---

`rest` and `graphql` sources can send request headers, with secret values read from environment variables. An API that needs only a key in a header no longer takes a Node plugin.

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
