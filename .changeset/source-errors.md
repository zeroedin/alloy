---
type: minor
---

A `rest` or `graphql` source that fails to fetch now fails the build, as a `plugin` source already did. Before, the build printed a warning and went on, and pages that read the source rendered with nothing there.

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
