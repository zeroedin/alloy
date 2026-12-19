---
type: patch
---

In a heading, blockquote or table render hook, `markup.inner` now keeps the HTML you wrote inside the element, the same as the page shows without the hook. Before, the hook showed that HTML as text.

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
