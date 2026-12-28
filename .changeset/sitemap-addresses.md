---
type: patch
---

`sitemap.xml` now has the address of each page, and only of pages that exist:

- **A page that is a file has no slash after it.** `permalink: /contact.html` was listed as `https://example.com/contact.html/`.
- **A `permalink` without a slash at its start works.** `permalink: about/` was listed as `https://example.comabout/`. It now means `/about/` everywhere, `page.url` included, so a link to it works from every page. If a template adds the missing slash itself, as in `/{{ page.url }}`, take that slash out.
- **A page with `permalink: false` isn't listed.** It was listed as the homepage, `https://example.com/`, even on a site without one.
