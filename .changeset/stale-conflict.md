---
type: patch
---

In `alloy dev`, an output path conflict now leaves the browser's error overlay as soon as it's resolved. Before, after you added a `static/` file that goes to another file's path and then deleted it, the error stayed until you edited a page.

- **The other file is deleted:** the file that was held back is now copied. Before, it stayed out of the site.
- **More than one conflict:** the overlay lists them all, and only the resolved one goes away. Before, a new conflict could hide an earlier one.
