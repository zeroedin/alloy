---
type: patch
---

`alloy dev` and `alloy serve` now follow whole folders in `static/`, `assets/` and `passthrough` folders, so the site has the files that a build would give it:

- **A folder copied or moved in:** its files are copied, those in its subfolders too, and later edits to them are picked up. Before, none of them were, and the site got an empty file with the folder's name.
- **A folder renamed, moved out or deleted:** the files it had are removed from the site. Before, renaming or moving one left them there.
- **A file that conflicts with another output** is reported and left out, and the rest of the folder is copied.

`alloy dev` also no longer prints a warning for a file that `exclude` leaves out of a `passthrough` folder.

An `onFileChanged` hook now gets an event for each file in such a folder, and none for the folder itself.
