package template

import (
	"errors"
	"maps"
	"os"
	"regexp"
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
// that start with one of vars, variables the build gave the template. src is
// the template that was rendered, and includesDir is where its partials are.
//
// It returns none for a syntax error, which is about no value.
func FailingPaths(src, includesDir string, err *Error, vars map[string]interface{}) []ValuePath {
	var syntax *liquid.SyntaxError
	if err.Line == 0 || errors.As(err, &syntax) {
		return nil
	}
	s := &pathScan{includesDir: includesDir, known: map[string]map[string]bool{}, assigned: map[string]bool{}, vars: vars}
	known := make(map[string]bool, len(vars))
	for root := range vars {
		known[root] = true
	}
	s.visit("", src, known)

	if err.Partial != "" {
		b, readErr := os.ReadFile(err.Partial)
		if readErr != nil {
			return nil
		}
		src = string(b)
	}

	var paths []ValuePath
	s.statements(src, s.known[err.Partial], func(t statement, known map[string]bool) {
		if err.Line < t.first || err.Line > t.last {
			return
		}
		for _, path := range t.paths() {
			if _, ok := vars[path.Root]; !ok {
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
	known       map[string]map[string]bool // by the partial's file; "" is the template itself
	assigned    map[string]bool            // set by an assign, capture, increment or decrement in any of them
	vars        map[string]interface{}     // the variables the build gave
	dynamic     bool                       // a partial's name isn't in the template
}

// visit records what's known in the partial in file, or in the template when
// that's "", where it's used with known, and in the partials it uses. A
// variable is known in a partial only when it is everywhere the partial is
// used, by any of its names: card and ./card are the same file.
func (s *pathScan) visit(file, src string, known map[string]bool) {
	if before, ok := s.known[file]; ok {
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
	s.known[file] = known
	s.statements(src, known, func(t statement, known map[string]bool) {
		switch t.name {
		case "assign", "capture", "increment", "decrement":
			s.assigned[t.binds()] = true
		case "render", "include":
			m := partialUse.FindStringSubmatch(t.markup)
			if m == nil {
				s.dynamic = true
				return
			}
			partial := m[1] + m[2]
			if file, src := readPartial(s.includesDir, partial); src != "" {
				s.visit(file, src, s.knownIn(partial, t.name, m[3], known))
			}
		}
	})
}

var (
	// partialUse is a render or include tag's markup: the partial's name and
	// what comes after it.
	partialUse = regexp.MustCompile(`(?s)^\s*(?:'([^']*)'|"([^"]*)")(.*)$`)
	// partialObject is the with x as y, or for x as y, after the name.
	partialObject = regexp.MustCompile(`^(?:\s+(with|for)\s+(` + liquid.QuotedFragment.String() + `))?(?:\s+as\s+([\w-]+))?`)
	// partialArgument is one name: value.
	partialArgument = regexp.MustCompile(`([\w-]+)\s*:\s*("[^"]*"|'[^']*'|[^\s,]+)`)
)

// knownIn returns which variables are known in a partial that a tag, render
// or include, uses with args where known are. An include sees them all; a
// render sees only what it's given.
//
// The object in {% render 'card' with x as y %} wins over an argument y,
// unless x is empty. An include always sets one: without a with or for, it's
// the variable named like the partial, which is empty when there's none (issue
// #1720). An include, and a render with for, use a list item by item, so in
// the partial y isn't the list.
func (s *pathScan) knownIn(partial, tag, args string, known map[string]bool) map[string]bool {
	in := map[string]bool{}
	if tag == "include" {
		in = maps.Clone(known)
	}
	set := func(name, value string) {
		if name == value && known[name] {
			in[name] = true
		} else {
			delete(in, name)
		}
	}
	m := partialObject.FindStringSubmatch(args)
	byItem, object, name := m[1] == "for" || tag == "include", m[2], m[3]
	if name == "" {
		name = partial[strings.LastIndex(partial, "/")+1:]
	}
	if object == "" && tag == "include" {
		object = partial
	}
	argument := false // name is an argument too
	for _, m := range partialArgument.FindAllStringSubmatch(args, -1) {
		set(m[1], m[2])
		argument = argument || m[1] == name
	}
	if object == "" || argument && tag == "render" && object == name && s.vars[object] == nil {
		return in
	}
	set(name, object)
	if _, list := liquid.SliceItems(s.vars[object]); list && byItem {
		delete(in, name)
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
// the start of its markup. An increment or decrement has only the variable.
var binding = regexp.MustCompile(`^\s*['"]?([\w-]+)`)

// binds returns the variable t sets, or "".
func (t statement) binds() string {
	switch t.name {
	case "for", "tablerow", "assign", "capture":
		if m := binding.FindStringSubmatch(t.markup); m != nil {
			return m[1]
		}
	case "increment", "decrement":
		return strings.TrimSpace(t.markup)
	}
	return ""
}

// statements calls fn for each statement in src that isn't in a comment or a
// raw tag, with the variables among known that no loop around it sets.
func (s *pathScan) statements(src string, known map[string]bool, fn func(statement, map[string]bool)) {
	loops := []map[string]bool{known}
	visit := func(t statement) {
		if t.name == "#" { // a comment
			return
		}
		fn(t, loops[len(loops)-1])
		switch t.name {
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

	tz := newTokenList(src)
	line := 1
	for k := 0; k < len(tz.tokens); k++ {
		token := tz.tokens[k]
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
			end := k // the last token of its body, which is text
			if name == "comment" {
				end = tz.commentEnd(k)
			} else if rawEnds[name] != "" {
				end = tz.next(rawEnds[name])[k+1]
			}
			for k < end && k+1 < len(tz.tokens) {
				k++
				line += strings.Count(tz.tokens[k], "\n")
			}
			continue
		}
		at := first + strings.Count(token[:m[8]], "\n")
		texts := strings.Split(markup, "\n")
		for i := 0; i < len(texts); i++ {
			name, markup, ok := splitStatement(texts[i])
			for ok && name == "liquid" { // a statement can be one too
				name, markup, ok = splitStatement(markup)
			}
			if !ok {
				continue
			}
			visit(statement{name: name, markup: markup, first: at + i, last: at + i})
			if name == "comment" {
				i = commentStatementEnd(texts, i)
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
