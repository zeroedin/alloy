---
type: minor
---

`alloy build`, `alloy dev` and `alloy serve` take a new option, `--base-url`, which overrides `baseURL` for one run. Use it to build one site for more than one address, such as production, staging or a branch preview, without editing the config or keeping a second one.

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
