---
type: patch
---

`alloy dev` and `alloy serve` now use a folder of your site from the moment it's there. Before, only the folders that existed at startup were watched, and only a restart helped.

- **A folder created later:** add a first `static/robots.txt` or `data/team.yaml` while the server runs, and the file is copied or loaded. Later edits in the folder are seen too.
- **A folder moved away and back,** as a sync or a branch change can do: edits in it are seen again. When it's `content/`, the error in the browser goes away once the folder is back.

This goes for the folders under `structure` and `passthrough`. A folder under `watch` still has to be there at startup, but it can go away and come back too.
