---
type: patch
---

A hook that finishes after its time limit (`plugins.timeout`) now always counts as a timeout. Alloy drops its result, keeps the payload from before the hook and logs one timeout warning, and a late error no longer fails the build. Before, when the result and the time limit were both ready by the time Alloy checked, it picked one at random, so now and then a late result was used with no warning, or a late error failed the build. A hook that returns in time keeps its result, and its error still fails the build, even if Alloy reads it after the limit, for example on a busy machine. This applies to every hook with a time limit, per-page and batch hooks alike.
