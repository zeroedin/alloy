---
type: patch
---

An absolute `build.output` or `--output` inside the project now works as the relative one does:

```yaml
build:
  output: /home/me/site/public
```

- **`alloy dev` and `alloy serve` serve the pages.** Before, every address was a 404, and changed files were copied to a second folder with the whole path in it.
- **A build no longer deletes your source files.** Alloy refuses an output folder such as `content`, since a build empties it first. It didn't when the output folder or `structure.content` was written another way, such as with the full path or `../site/content`, and the files in there were deleted. For example, `alloy build --output "$PWD/content"` now stops too: `output directory "content" conflicts with managed directory "content"`. The same goes for the other `structure` folders.
- **A plugin's `onBuildComplete` hook gets the relative path.** `outputDir` is now `public` here, not `/home/me/site/public`. If a Node plugin needs the full path, `path.resolve(outputDir)` gives it.
