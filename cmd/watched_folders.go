package cmd

import (
	"io/fs"
	"maps"
	"path/filepath"
	"slices"

	"github.com/fsnotify/fsnotify"
)

// watchedFolders is what the watcher has seen in the folders it watches. The
// system reports a folder that's added, moved or renamed, and not the files in
// it (issue #1673).
type watchedFolders struct {
	watcher *fsnotify.Watcher
	// entries has the names in each folder. A folder that's gone has none,
	// and stays here: the system can report it more than once.
	entries map[string]map[string]bool
}

func newWatchedFolders(watcher *fsnotify.Watcher) *watchedFolders {
	return &watchedFolders{watcher: watcher, entries: map[string]map[string]bool{}}
}

// add watches the folder at root and each one in it, and returns the files in
// them that it hadn't seen. A folder is watched before it's read, so a file
// written meanwhile isn't missed.
func (w *watchedFolders) add(root string) ([]string, error) {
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
		w.addEntry(path)
		if w.entries[path] == nil {
			w.entries[path] = map[string]bool{}
		}
		return w.watcher.Add(path)
	})
	return files, err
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
	names, isFolder := w.entries[path]
	if !isFolder {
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
