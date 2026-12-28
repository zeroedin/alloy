---
layout: doc
title: "Config-Driven SSR"
nav_weight: 20
description: "Pipe rendered HTML through an external SSR command via a config-driven ssr: block, an experimental alternative to plugin-based SSR."
---

<aside>
This feature is experimental and may change. The <a href="/advanced/ssr/">plugin-based approach</a> is the recommended way to add SSR today.
</aside>

Alloy supports an `ssr:` config block that pipes rendered HTML through an external command via stdin/stdout:

```yaml
# alloy.config.yaml
ssr:
  command: "node ssr-worker.mjs"
  mode: "exec"
  timeout: "10s"
```

With this config, every page containing custom element tags is sent through the configured command for server-side rendering.

## Component directory

Alloy looks for SSR component source files in `components/` by default. To use a different directory, set `structure.components`:

```yaml
structure:
  components: "elements"
```

During `alloy serve`, Alloy watches this directory and re-renders pages that use changed components. See [Configuration — structure](/configuration/#structure) for all directory overrides.

## Exec vs stream modes

| Mode | Behavior | Best for |
|---|---|---|
| `exec` (default) | Spawns a new process for each page | Stateless workers, maximum isolation |
| `stream` | Starts one persistent subprocess, pages piped sequentially | Faster builds, shared state between pages |

In `exec` mode, the command starts and stops for every page that contains custom elements. In `stream` mode, Alloy starts the command once and pipes pages through it one at a time. If a page fails, Alloy starts the command again and sends that page once more, so anything the command kept in memory is gone. Stream mode avoids repeated startup costs but requires the worker to handle sequential input correctly.

## Timeout

`ssr.timeout` is how long the command can take for one page. It needs a unit, such as `10s` or `500ms`. The default is `30s`.

When the command takes longer, or fails, the build still passes. In `stream` mode, the page first gets a second try, with its own timeout. If that works, there's no warning. Otherwise the page is written without server-side rendering, and a warning names it:

```text
warning: SSR failed for index.md: signal: killed
```

## SSR worker example

The SSR command can be any executable that reads HTML from stdin and writes the rendered HTML to stdout. It gets what's inside the page's `<body>`. This one renders Lit components in `exec` mode:

```js
// ssr-worker.mjs
import { render } from '@lit-labs/ssr';
import { collectResult } from '@lit-labs/ssr/lib/render-result.js';
import { html } from 'lit';
import './components/my-greeting.mjs';

let input = '';
for await (const chunk of process.stdin) input += chunk;

// Lit renders templates, so the HTML goes in as a template without values.
const strings = Object.assign([input], { raw: [input] });
process.stdout.write(await collectResult(render(html(strings))));
```

It needs `lit` and `@lit-labs/ssr` from npm, and your component definitions:

```js
// components/my-greeting.mjs
import { LitElement, html } from 'lit';

class MyGreeting extends LitElement {
  static properties = { name: {} };
  render() { return html`<p>Hello, ${this.name}!</p>`; }
}
customElements.define('my-greeting', MyGreeting);
```

In `stream` mode, the command keeps running. Each page comes in with a NUL character (`\0`) after it, and each reply has to end with one too.
