---
type: patch
---

Node plugins no longer fail now and then with `writing to node: write |1: broken pipe`, `reading response header: EOF` or `Cannot find module '…/.alloy/bridge.mjs'`. Every Node process used to run the same `.alloy/bridge.mjs`. The worker pool starts its processes at the same time, so one could load the file while another was rewriting it, and one process stopping deleted the file another still needed. Each Node process now runs its own `.alloy/bridge-*.mjs`, which is deleted when that process stops.

With `plugins.workers: 3` and an `onPageRendered` hook that appends `process.argv[1]`'s file name to each of 6 pages:

| | Script each page names |
|---|---|
| Before | `bridge.mjs` on all 6 pages |
| Now | `bridge-1777958012.mjs`, `bridge-677633929.mjs` and `bridge-802240434.mjs`, on 2 pages each |
