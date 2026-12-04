---
type: patch
---

A hook result that arrives after the time limit (`plugins.timeout`) now always counts as a timeout. Alloy drops it, keeps the payload from before the hook and logs one timeout warning. Before, when the result and the time limit were both ready by the time Alloy checked, it picked one at random, so now and then a late result was used with no warning, or a late error failed the build. A result or an error that arrives in time is handled as before. This applies to every hook with a time limit, per-page and batch hooks alike.
