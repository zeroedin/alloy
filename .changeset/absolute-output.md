---
type: patch
---

An absolute `build.output` or `--output` inside the project now works as the relative one does:

```yaml
build:
  output: /home/me/site/public
```

- **`alloy dev` and `alloy serve` serve the pages.** Before, every address was a 404, and changed files were copied to a second folder with the whole path in it.
- **A build no longer deletes your source files.** Alloy refuses an output folder such as `content`, since a build empties it first. It didn't when you wrote the full path, for example with `alloy build --output "$PWD/content"`, and the files in there were deleted. Now that stops the build too: `output directory "content" conflicts with managed directory "content"`.
