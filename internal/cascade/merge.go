package cascade

import (
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/zeroedin/alloy/internal/ordered"
	"github.com/zeroedin/alloy/internal/sitetime"
)

// DeepMerge merges overlay into base following Alloy's rules:
// - Objects are deep-merged (nested keys merge recursively)
// - Arrays are replaced (not concatenated)
//
// An object is a map, or the *ordered.Map that a data file gives. The result is
// new, and base and overlay stay as they are: pages share them.
func DeepMerge(base, overlay map[string]interface{}) map[string]interface{} {
	if base == nil && overlay == nil {
		return nil
	}
	if base == nil {
		return copyMap(overlay)
	}
	if overlay == nil || len(overlay) == 0 {
		return copyMap(base)
	}

	result := copyMap(base)
	for k, ov := range overlay {
		bv, exists := result[k]
		if !exists {
			result[k] = ov
			continue
		}
		result[k] = mergeValue(bv, ov)
	}
	return result
}

// mergeValue returns overlay merged into base when both are objects, and
// overlay when they aren't.
func mergeValue(base, overlay interface{}) interface{} {
	bMap, bIsMap := asMap(base)
	oMap, oIsMap := asMap(overlay)
	if bIsMap && oIsMap {
		return DeepMerge(bMap, oMap)
	}
	return overlay
}

// asMap returns the keys and values of the object v.
func asMap(v interface{}) (map[string]interface{}, bool) {
	switch v := v.(type) {
	case map[string]interface{}:
		return v, true
	case *ordered.Map:
		m := make(map[string]interface{}, v.Len())
		for _, e := range v.Entries() {
			m[e.Key] = e.Value
		}
		return m, true
	}
	return nil, false
}

// copyMap creates a shallow copy of a map.
func copyMap(m map[string]interface{}) map[string]interface{} {
	if m == nil {
		return nil
	}
	result := make(map[string]interface{}, len(m))
	for k, v := range m {
		result[k] = v
	}
	return result
}

// folderDataNames are the names of a folder's data file. When a folder has
// both, the last one counts.
var folderDataNames = []string{"_data.yaml", "_data.yml"}

// readFolderData reads the _data.yaml at path. setsSlug says it has a slug,
// which is left out: a folder can't set its pages' slug. Each page's URL is
// worked out before the folder data reaches its front matter, so page.slug
// would differ from the URL (issue #1572).
func readFolderData(path string) (data map[string]interface{}, setsSlug bool, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	// Dates without an offset are read in the site's zone (issue #1553).
	if err := sitetime.UnmarshalYAML(b, &data); err != nil {
		return nil, false, err
	}
	sitetime.InZone(data)
	_, setsSlug = data["slug"]
	delete(data, "slug")
	return data, setsSlug, nil
}

// FolderFile is a _data.yaml and what it sets.
type FolderFile struct {
	Path string
	Data map[string]interface{}
}

// FolderFiles returns each _data.yaml that the page at relPath gets data
// from, from the content directory down to the page's own folder: the order
// LoadDirectoryCascade merges them in (issue #1543). Like it, this skips a
// folder with that name.
func FolderFiles(contentDir, relPath string) ([]FolderFile, error) {
	dirs := []string{contentDir}
	if parent := filepath.Dir(filepath.FromSlash(relPath)); parent != "." {
		dir := contentDir
		for _, name := range strings.Split(parent, string(filepath.Separator)) {
			dir = filepath.Join(dir, name)
			dirs = append(dirs, dir)
		}
	}
	var files []FolderFile
	for _, dir := range dirs {
		for _, name := range slices.Backward(folderDataNames) {
			path := filepath.Join(dir, name)
			if info, err := os.Stat(path); err == nil && info.IsDir() {
				continue
			}
			data, _, err := readFolderData(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			files = append(files, FolderFile{Path: path, Data: data})
			break
		}
	}
	return files, nil
}

// LoadDirectoryCascade loads and merges _data.yaml files from root through
// nested directories, producing the cumulative data at each level.
// Returns a map of directory path -> merged data at that level.
//
// Uses a two-pass approach: first collects raw _data.yaml contents, then
// accumulates in depth order so that (a) parent data is always available
// before children regardless of WalkDir ordering, and (b) gaps in the
// _data.yaml chain are bridged by walking up to the nearest ancestor.
func LoadDirectoryCascade(contentDir string) (map[string]map[string]interface{}, error) {
	raw := make(map[string]map[string]interface{})

	contentDir = filepath.Clean(contentDir)
	baseName := filepath.Base(contentDir)
	var slugFiles []string

	err := filepath.WalkDir(contentDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !slices.Contains(folderDataNames, d.Name()) {
			return nil
		}

		data, setsSlug, err := readFolderData(path)
		if err != nil {
			return err
		}
		if setsSlug {
			slugFiles = append(slugFiles, path)
		}

		dir := filepath.Dir(path)
		rel, err := filepath.Rel(filepath.Dir(contentDir), dir)
		if err != nil {
			return err
		}
		key := strings.ReplaceAll(rel, string(filepath.Separator), "/")
		if !strings.HasSuffix(key, "/") {
			key += "/"
		}

		raw[key] = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	warnSlugFiles(contentDir, slugFiles)

	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return strings.Count(keys[i], "/") < strings.Count(keys[j], "/")
	})

	result := make(map[string]map[string]interface{}, len(raw))
	for _, key := range keys {
		data := raw[key]
		parentKey := key
		for {
			next := findParentKey(parentKey, baseName)
			if next == parentKey {
				break
			}
			parentKey = next
			if parentData, ok := result[parentKey]; ok {
				data = DeepMerge(parentData, data)
				break
			}
		}
		result[key] = data
	}

	return result, nil
}

// slugWarned holds, for each content directory, the _data.yaml files that
// set slug as of its last load.
var (
	slugWarnedMu sync.Mutex
	slugWarned   = make(map[string]map[string]bool)
)

// warnSlugFiles warns about each _data.yaml in files, which set slug. alloy
// dev loads the cascade at startup and again on each rebuild, so a file that
// already set slug on the last load isn't warned about again.
func warnSlugFiles(contentDir string, files []string) {
	slugWarnedMu.Lock()
	defer slugWarnedMu.Unlock()
	before := slugWarned[contentDir]
	now := make(map[string]bool, len(files))
	for _, path := range files {
		now[path] = true
		if !before[path] {
			log.Printf("warning: slug in %s has no effect: a page's slug comes from its own front matter, its title or its file name", displayPath(path))
		}
	}
	slugWarned[contentDir] = now
}

// displayPath returns path relative to the current directory when it's
// inside it, else path as it is.
func displayPath(path string) string {
	wd, err := os.Getwd()
	if err != nil {
		return path
	}
	rel, err := filepath.Rel(wd, path)
	if err != nil || !filepath.IsLocal(rel) {
		return path
	}
	return rel
}

// FindCascadeData walks up the directory tree from a page's directory to find
// the nearest ancestor with cascade data. Returns nil when no ancestor has data.
// LoadDirectoryCascade already accumulates ancestor data into each directory
// entry, so returning the nearest match is sufficient.
func FindCascadeData(cascadeData map[string]map[string]interface{}, contentBase, relPath string) map[string]interface{} {
	dir := filepath.Dir(relPath)
	for {
		var key string
		if dir == "." {
			key = contentBase + "/"
		} else {
			key = contentBase + "/" + filepath.ToSlash(dir) + "/"
		}
		if data, ok := cascadeData[key]; ok {
			return data
		}
		if dir == "." {
			break
		}
		dir = filepath.Dir(dir)
	}
	return nil
}

// findParentKey finds the parent cascade key for a given directory key.
func findParentKey(key, baseName string) string {
	// Remove trailing slash, get parent dir, add trailing slash
	trimmed := strings.TrimSuffix(key, "/")
	parent := filepath.Dir(trimmed)
	parent = strings.ReplaceAll(parent, string(filepath.Separator), "/")
	if !strings.HasSuffix(parent, "/") {
		parent += "/"
	}
	return parent
}
