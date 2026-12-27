package template

import (
	"errors"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Notifuse/liquidgo/v5/liquid"
)

// This file reads which values the line of a failing template uses, so that
// a build error can say where each came from (issue #1543).

// ValuePath is a value as a template reads it: page.count is the key count
// of the variable page.
type ValuePath struct {
	Root string
	Keys []interface{} // a string, an int, or a ValuePath that holds the key
	// Known says that Root is the variable the build gave the template, and
	// not another one with its name, such as a loop's.
	Known bool
}

// FailingPaths returns the paths in the tags on the line err is about, those
// that start with one of roots, variables the build gave the template. src is
// the template that was rendered, and includesDir is where its partials are.
//
// It returns none for a syntax error, which is about no value.
func FailingPaths(src, includesDir string, err *Error, roots []string) []ValuePath {
	var syntax *liquid.SyntaxError
	if err.Line == 0 || errors.As(err, &syntax) {
		return nil
	}
	s := &pathScan{includesDir: includesDir, known: map[string]map[string]bool{}, assigned: map[string]bool{}}
	known := make(map[string]bool, len(roots))
	for _, root := range roots {
		known[root] = true
	}
	s.visit("", src, known)

	name := "" // the template that was rendered
	if err.Partial != "" {
		rel, relErr := filepath.Rel(includesDir, err.Partial)
		if relErr != nil {
			return nil
		}
		name = strings.TrimSuffix(filepath.ToSlash(rel), filepath.Ext(rel))
		_, src = readPartial(includesDir, name)
	}

	var paths []ValuePath
	s.statements(src, s.known[name], func(t statement, known map[string]bool) {
		if err.Line < t.first || err.Line > t.last {
			return
		}
		for _, path := range t.paths() {
			if !slices.Contains(roots, path.Root) {
				continue
			}
			paths = append(paths, s.withKnown(path, known))
		}
	})
	return paths
}

// withKnown sets Known in path and in the paths among its keys.
func (s *pathScan) withKnown(path ValuePath, known map[string]bool) ValuePath {
	path.Known = known[path.Root] && !s.assigned[path.Root] && !s.dynamic
	for i, key := range path.Keys {
		if key, ok := key.(ValuePath); ok {
			path.Keys[i] = s.withKnown(key, known)
		}
	}
	return path
}

// pathScan works out, in a template and the partials it uses, which
// variables are still those the build gave the template.
type pathScan struct {
	includesDir string
	known       map[string]map[string]bool // by partial; "" is the template itself
	assigned    map[string]bool            // set by an assign or capture in any of them
	dynamic     bool                       // a partial's name isn't in the template
}

// visit records what's known in the template name, where it's used with
// known, and in the partials it uses. A variable is known in a partial only
// when it is everywhere the partial is used.
func (s *pathScan) visit(name, src string, known map[string]bool) {
	if before, ok := s.known[name]; ok {
		both := map[string]bool{}
		for root := range known {
			if before[root] {
				both[root] = true
			}
		}
		if maps.Equal(both, before) {
			return
		}
		known = both
	}
	s.known[name] = known
	s.statements(src, known, func(t statement, known map[string]bool) {
		switch t.name {
		case "assign", "capture":
			s.assigned[t.binds()] = true
		case "render", "include":
			m := partialUse.FindStringSubmatch(t.markup)
			if m == nil {
				s.dynamic = true
				return
			}
			partial := m[1] + m[2]
			if _, src := readPartial(s.includesDir, partial); src != "" {
				s.visit(partial, src, knownIn(partial, t.name, m[3], known))
			}
		}
	})
}

var (
	// partialUse is a render or include tag's markup: the partial's name and
	// what comes after it.
	partialUse = regexp.MustCompile(`(?s)^\s*(?:'([^']*)'|"([^"]*)")(.*)$`)
	// partialObject is {% render 'card' with x as y %}, or for x as y.
	partialObject = regexp.MustCompile(`^[\s,]*(?:with|for)\s+[^\s,]+(?:\s+as\s+([\w-]+))?`)
	// partialArgument is one name: value.
	partialArgument = regexp.MustCompile(`([\w-]+)\s*:\s*("[^"]*"|'[^']*'|[^\s,]+)`)
)

// knownIn returns which variables are known in a partial that a tag, render
// or include, uses with args where known are. An include sees them all; a
// render sees only what it's given.
func knownIn(partial, tag, args string, known map[string]bool) map[string]bool {
	in := map[string]bool{}
	if tag == "include" {
		in = maps.Clone(known)
	}
	if m := partialObject.FindStringSubmatch(args); m != nil {
		name := m[1]
		if name == "" {
			name = partial[strings.LastIndex(partial, "/")+1:]
		}
		delete(in, name)
	}
	for _, m := range partialArgument.FindAllStringSubmatch(args, -1) {
		if name, value := m[1], m[2]; name == value && known[name] {
			in[name] = true
		} else {
			delete(in, name)
		}
	}
	return in
}

// statement is a variable, a tag, or a statement in a {% liquid %} tag.
type statement struct {
	name        string // "" for a variable
	markup      string
	first, last int // the lines it starts and ends on, from 1
}

// binding is the variable that a for, tablerow, assign or capture sets, at
// the start of its markup.
var binding = regexp.MustCompile(`^\s*['"]?([\w-]+)`)

// binds returns the variable t sets, or "".
func (t statement) binds() string {
	switch t.name {
	case "for", "tablerow", "assign", "capture":
		if m := binding.FindStringSubmatch(t.markup); m != nil {
			return m[1]
		}
	}
	return ""
}

// statements calls fn for each statement in src that isn't in a comment or a
// raw tag, with the variables among known that no loop around it sets.
func (s *pathScan) statements(src string, known map[string]bool, fn func(statement, map[string]bool)) {
	loops := []map[string]bool{known}
	skipTo := ""
	visit := func(t statement) {
		if skipTo != "" {
			if t.name == skipTo {
				skipTo = ""
			}
			return
		}
		if t.name == "#" { // a comment
			return
		}
		fn(t, loops[len(loops)-1])
		switch t.name {
		case "comment", "raw", "doc":
			skipTo = "end" + t.name
		case "for", "tablerow":
			inner := maps.Clone(loops[len(loops)-1])
			delete(inner, t.binds())
			loops = append(loops, inner)
		case "endfor", "endtablerow":
			if len(loops) > 1 {
				loops = loops[:len(loops)-1]
			}
		}
	}

	line := 1
	for _, token := range newTokenList(src).tokens {
		first := line
		line += strings.Count(token, "\n")
		if strings.HasPrefix(token, "{{") {
			markup := strings.TrimSuffix(strings.TrimPrefix(token, "{{"), "}}")
			markup = strings.TrimSuffix(strings.TrimPrefix(markup, "-"), "-")
			visit(statement{markup: markup, first: first, last: line})
			continue
		}
		m := liquidTag.FindStringSubmatchIndex(token)
		if m == nil {
			continue
		}
		name, markup := token[m[4]:m[5]], token[m[8]:m[9]]
		if name != "liquid" {
			visit(statement{name: name, markup: markup, first: first, last: line})
			continue
		}
		at := first + strings.Count(token[:m[8]], "\n")
		for i, text := range strings.Split(markup, "\n") {
			if name, markup, ok := splitStatement(text); ok {
				visit(statement{name: name, markup: markup, first: at + i, last: at + i})
			}
		}
	}
}

// paths returns the paths of the values t reads.
func (t statement) paths() []ValuePath {
	text := t.markup
	if t.binds() != "" {
		text = text[len(binding.FindString(text)):]
	}
	var paths []ValuePath
	skip := false // the next name isn't a value: a filter's, or one after as
	for i := 0; i < len(text); {
		switch c := text[i]; {
		case c == '\'' || c == '"':
			end := strings.IndexByte(text[i+1:], c)
			if end < 0 {
				return paths
			}
			i += end + 2
		case isNameByte(c):
			path, end := parsePath(text, i)
			i = end
			named := strings.HasPrefix(strings.TrimLeft(text[end:], " \t\r\n"), ":")
			if !skip && !named && (c < '0' || c > '9') {
				paths = append(paths, path)
			}
			skip = path.Root == "as" && len(path.Keys) == 0
		default:
			if c == '|' {
				skip = true
			}
			i++
		}
	}
	return paths
}

func isNameByte(c byte) bool {
	return c == '_' || c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// parsePath reads the path that starts at text[i], with a name, and returns
// it and where it ends.
func parsePath(text string, i int) (ValuePath, int) {
	name := func() string {
		start := i
		for i < len(text) && isNameByte(text[i]) {
			i++
		}
		if i < len(text) && text[i] == '?' {
			i++
		}
		return text[start:i]
	}
	space := func() {
		for i < len(text) && strings.IndexByte(" \t\r\n", text[i]) >= 0 {
			i++
		}
	}
	path := ValuePath{Root: name()}
	for i < len(text) {
		if text[i] == '.' && i+1 < len(text) && isNameByte(text[i+1]) {
			i++
			path.Keys = append(path.Keys, name())
			continue
		}
		if text[i] != '[' {
			break
		}
		i++
		space()
		if i == len(text) {
			break
		}
		if c := text[i]; c == '\'' || c == '"' {
			end := strings.IndexByte(text[i+1:], c)
			if end < 0 {
				return path, len(text)
			}
			path.Keys = append(path.Keys, text[i+1:i+1+end])
			i += end + 2
		} else {
			key, end := parsePath(text, i)
			if end == i {
				return path, len(text)
			}
			i = end
			if n, err := strconv.Atoi(key.Root); err == nil {
				path.Keys = append(path.Keys, n)
			} else {
				path.Keys = append(path.Keys, key)
			}
		}
		space()
		if i < len(text) && text[i] == ']' {
			i++
		}
	}
	return path, i
}
