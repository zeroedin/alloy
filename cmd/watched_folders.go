package cmd

import (
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fsnotify/fsnotify"
)

// watchedFolders is what the watcher has seen in the folders it watches. The
// system reports a folder that's added, moved or renamed, and not the files in
// it (issue #1673).
type watchedFolders struct {
	watcher *fsnotify.Watcher
	project string
	// used has the folders that the site uses, whether or not they're there
	// (issue #1691). One can be a single file instead (issue #1782).
	used []string
	// unwatched has the folders to leave out, also in one that the site uses.
	unwatched []string
	// entries has the names in each folder. A folder that's gone has none,
	// and stays here: the system can report it more than once.
	entries map[string]map[string]bool
}

// newWatchedFolders watches the folders in used, and those that may get one,
// without the folders in unwatched.
func newWatchedFolders(watcher *fsnotify.Watcher, project string, used, unwatched []string) *watchedFolders {
	w := &watchedFolders{watcher: watcher, project: project, entries: map[string]map[string]bool{}}
	resolve := func(folders []string) []string {
		var resolved []string
		for _, folder := range folders {
			if !filepath.IsAbs(folder) {
				folder = filepath.Join(project, folder)
			}
			resolved = append(resolved, filepath.Clean(folder))
		}
		return resolved
	}
	w.used, w.unwatched = resolve(used), resolve(unwatched)
	for _, folder := range w.used {
		w.open(folder)
	}
	return w
}

// change returns the files that event added or changed, and those it removed.
// Only a file in a folder that the site uses counts.
func (w *watchedFolders) change(event fsnotify.Event) (changed, removed []string) {
	path := filepath.Clean(event.Name)
	if w.leavesOut(path) {
		return nil, nil
	}
	inUse := false
	var usedInPath []string
	for _, folder := range w.used {
		if _, seen := w.entries[path]; folder == path && !seen && !isFolder(path) {
			inUse = true // a single file
		} else if isIn(folder, path) {
			usedInPath = append(usedInPath, folder)
		} else if isIn(path, folder) {
			inUse = true
		}
	}

	switch {
	case event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename):
		if inUse {
			removed = w.remove(path)
		}
		for _, folder := range usedInPath {
			if _, seen := w.entries[folder]; seen {
				removed = append(removed, w.remove(folder)...)
			}
		}
		if len(usedInPath) > 0 {
			// The folders between are still watched under their old name.
			for _, folder := range w.watcher.WatchList() {
				if isIn(folder, path) {
					_ = w.watcher.Remove(folder)
				}
			}
		}
	case isFolder(path):
		if !event.Has(fsnotify.Create) {
			return nil, nil
		}
		if inUse {
			changed = w.add(path)
		}
	case inUse:
		w.addFile(path)
		return []string{path}, nil
	default:
		return nil, nil
	}
	// After a removal too: one can be back already.
	for _, folder := range usedInPath {
		changed = append(changed, w.open(folder)...)
	}
	return changed, removed
}

// open watches folder, one that the site uses, and returns the files in it
// that it hadn't seen. The system reports a new folder only to a watch on the
// one it's in. So each folder above is watched too, without the others in it,
// up to the one that the project is in as well.
func (w *watchedFolders) open(folder string) []string {
	var above []string
	for path := folder; !isIn(w.project, path) && path != filepath.Dir(path); {
		path = filepath.Dir(path)
		above = append(above, path)
	}
	// From the top: one that isn't there yet is then reported.
	for _, path := range slices.Backward(above) {
		_ = w.watcher.Add(path)
	}
	if !isFolder(folder) {
		return nil
	}
	return w.add(folder)
}

// add watches the folder at root and each one in it, and returns the files in
// them that it hadn't seen. A folder is watched before it's read, so a file
// written meanwhile isn't missed.
func (w *watchedFolders) add(root string) []string {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			if w.addFile(path) {
				files = append(files, path)
			}
			return nil
		}
		if w.leavesOut(path) {
			return filepath.SkipDir
		}
		w.addEntry(path)
		if w.entries[path] == nil {
			w.entries[path] = map[string]bool{}
		}
		return w.watcher.Add(path)
	})
	if err != nil {
		log.Printf("warning: watching %s: %v", w.rel(root), err)
	}
	return files
}

// addFile remembers the file at path, and reports whether it's new.
func (w *watchedFolders) addFile(path string) bool {
	delete(w.entries, path) // a folder may have had this name before
	return w.addEntry(path)
}

// addEntry adds path to its folder, and reports whether it's new there.
func (w *watchedFolders) addEntry(path string) bool {
	folder := w.entries[filepath.Dir(path)]
	if folder == nil || folder[filepath.Base(path)] {
		return false
	}
	folder[filepath.Base(path)] = true
	return true
}

// remove forgets path, and returns the files that went with it: those in its
// folders when it was a folder, and path itself when it wasn't.
func (w *watchedFolders) remove(path string) []string {
	delete(w.entries[filepath.Dir(path)], filepath.Base(path))
	names, wasFolder := w.entries[path]
	if !wasFolder {
		return []string{path}
	}
	var files []string
	for _, name := range slices.Sorted(maps.Keys(names)) {
		files = append(files, w.remove(filepath.Join(path, name))...)
	}
	w.entries[path] = nil
	// A folder that was moved would still be watched, under its old name.
	// The error is that it isn't watched anymore.
	_ = w.watcher.Remove(path)
	return files
}

// leavesOut reports whether path is in a folder that isn't watched.
func (w *watchedFolders) leavesOut(path string) bool {
	return slices.ContainsFunc(w.unwatched, func(folder string) bool { return isIn(path, folder) })
}

// rel returns path from the project's folder, and one outside it as it is.
func (w *watchedFolders) rel(path string) string {
	if !isIn(path, w.project) {
		return path
	}
	rel, _ := filepath.Rel(w.project, path)
	return rel
}

// isIn reports whether path is folder, or in it.
func isIn(path, folder string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
