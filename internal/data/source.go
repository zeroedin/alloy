package data

import (
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// This file finds where a value is written in the data files, for an error
// that says where a failing value came from (issue #1543). A key is a string
// for a map and an int for a list.

// FindFile returns the data file in dir that keys lead to, as LoadDirectory
// names them, and the keys that are left inside it: nav, main and items lead
// to items in nav/main.yaml. It returns "" when there's none.
func FindFile(dir string, keys []interface{}) (path string, rest []interface{}) {
	for i, key := range keys {
		name, ok := key.(string)
		if !ok {
			return "", nil
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return "", nil
		}
		for _, entry := range entries {
			ext := filepath.Ext(entry.Name())
			if entry.IsDir() || strings.TrimSuffix(entry.Name(), ext) != name {
				continue
			}
			switch strings.ToLower(ext) {
			case ".yaml", ".yml", ".toml", ".json", ".csv":
				return filepath.Join(dir, entry.Name()), keys[i+1:]
			}
		}
		dir = filepath.Join(dir, name)
	}
	return "", nil
}

// Load returns what LoadDirectory makes of the data file at path.
func Load(path string) (interface{}, error) {
	if strings.EqualFold(filepath.Ext(path), ".csv") {
		return LoadCSV(path)
	}
	return LoadFileAny(path)
}

// YAMLLine returns the line of src, a YAML document that loads, where the
// value keys lead to is written, or 0.
func YAMLLine(src []byte, keys []interface{}) int {
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil || len(doc.Content) == 0 {
		return 0
	}
	node, line := doc.Content[0], 0
	for _, key := range keys {
		if node, line = yamlEntry(node, key); node == nil {
			return 0
		}
	}
	return line
}

// yamlEntry returns the value key has in n, and the line it starts on, with
// its key. It returns nil when n has no such key.
func yamlEntry(n *yaml.Node, key interface{}) (*yaml.Node, int) {
	if n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	switch n.Kind {
	case yaml.SequenceNode:
		if i, ok := key.(int); ok && i >= 0 && i < len(n.Content) {
			return n.Content[i], n.Content[i].Line
		}
	case yaml.MappingNode:
		var merged []*yaml.Node
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if isYAMLMergeKey(k) {
				merged = append(merged, v)
			} else if name, err := new(yamlWalker).keyName(k); err == nil && name == key {
				return v, k.Line
			}
		}
		// The mapping's own keys win over those a merge key brings in.
		for _, v := range merged {
			if v.Kind == yaml.AliasNode {
				v = v.Alias
			}
			sources := []*yaml.Node{v}
			if v.Kind == yaml.SequenceNode {
				sources = v.Content
			}
			for _, source := range sources {
				if found, line := yamlEntry(source, key); found != nil {
					return found, line
				}
			}
		}
	}
	return nil, 0
}
