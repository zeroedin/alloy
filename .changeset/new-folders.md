---
type: patch
---

`alloy dev` and `alloy serve` now follow whole folders in `static/`, `assets/` and `passthrough` folders, so the site has the files that a build would give it:

- **A folder copied or moved in:** its files are copied, those in its subfolders too, and later edits to them are picked up. Before, none of them were, and the site got an empty file with the folder's name.
- **A folder renamed, moved out or deleted:** the files it had are removed from the site. Before, renaming or moving one left them there.
- **A file that conflicts with another output:** `alloy dev` reports it, leaves it out and copies the rest of the folder. `alloy serve` stops with the error, as it does for any conflict.
- **A folder that `exclude` names** is left out with everything in it when `from` is a folder. Before, a file in one was copied to the site when you edited it. When `from` is a glob, such as `shared/**/*`, `exclude` is still compared with each file, as in a build: write `private/**` to leave out what's in `private`.

`alloy dev` also no longer prints a warning for a file that `exclude` leaves out of a `passthrough` folder.

In `alloy dev`, an `onFileChanged` hook now gets an event for each file in such a folder, and none for the folder itself.
