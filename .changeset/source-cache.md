---
type: patch
---

`cache` now works for `rest` and `graphql` sources. A source with `cache: N` is fetched once, then read from `.alloy/fetch-cache/` until the saved copy is N seconds old. Before, these sources were fetched on every build, whatever `cache` said, and `graphql` sources were never cached.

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
