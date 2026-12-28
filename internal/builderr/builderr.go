// Package builderr keeps what's known about a build failure as the error
// goes up through the pipeline, and reports it to the terminal, the alloy
// dev overlay and .alloy/build-errors.json (issue #1542).
package builderr

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The pipeline stages a failure can come from.
const (
	StageConfig  = "config"  // the config file
	StageContent = "content" // front matter and content discovery
	StageData    = "data"    // data files
	StageHook    = "hook"    // a plugin hook
	StageRender  = "render"  // templates, filters and shortcodes
	StageLinks   = "links"   // broken links in the finished pages
)

// Error adds what one layer of the pipeline knows about a failure to Err.
// Its message is Err's, so wrapping an error never changes what's printed.
// Layers can nest: each sets only the fields it knows, and Describe
// combines them.
type Error struct {
	Stage  string
	Hook   string // the hook that failed, such as "onPagesReady"
	File   string // the file that failed
	Line   int    // the line in File, from 1; 0 when it isn't known
	Page   string // the content file of the page being built
	Markup string // the failing markup, when it isn't line Line of File
	Values []Value
	// Untraced says that the failing line reads values, and that where they
	// came from isn't known.
	Untraced bool
	Err      error
}

// Value says where a value on the failing line came from: the file, or the
// plugin hook, that set it (issue #1543), or that nothing did (issue #1686).
type Value struct {
	Name   string `json:"name"` // as in page.count or site.data.team[1].count
	File   string `json:"file,omitempty"`
	Line   int    `json:"line,omitempty"`   // the line in File, from 1; 0 when it isn't known
	Plugin string `json:"plugin,omitempty"` // the plugin's file
	Hook   string `json:"hook,omitempty"`
	Unset  bool   `json:"unset,omitempty"`
}

// String returns v as the terminal and the overlay show it.
func (v Value) String() string {
	if v.Unset {
		return v.Name + " isn't set"
	}
	if v.Plugin != "" {
		return fmt.Sprintf("%s was set by %s in %s", v.Name, v.Plugin, v.Hook)
	}
	if v.Line > 0 {
		return fmt.Sprintf("%s came from %s, line %d", v.Name, v.File, v.Line)
	}
	return fmt.Sprintf("%s came from %s", v.Name, v.File)
}

func (e *Error) Error() string { return e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }

// hiddenError is an error whose texts go through hide when they're read.
type hiddenError struct {
	err  error
	hide func(string) string
}

func (e *hiddenError) Error() string { return e.hide(e.err.Error()) }

func (e *hiddenError) Unwrap() error { return e.err }

// Hide returns err with hide applied to its message, and to every text that
// Describe finds in it, such as the failing markup (issue #1777).
func Hide(err error, hide func(string) string) error {
	if _, ok := err.(*hiddenError); ok || err == nil {
		return err
	}
	return &hiddenError{err, hide}
}

// Report is a build failure as tools read it. Its JSON form is one entry in
// .alloy/build-errors.json. Paths are from the project root, with forward
// slashes. A field that isn't known is left out.
type Report struct {
	Stage    string  `json:"stage,omitempty"`
	Hook     string  `json:"hook,omitempty"`
	Message  string  `json:"message"`
	File     string  `json:"file,omitempty"`
	Line     int     `json:"line,omitempty"`
	Page     string  `json:"page,omitempty"`
	Markup   string  `json:"markup,omitempty"`
	Values   []Value `json:"values,omitempty"`
	Untraced bool    `json:"-"`
}

// Warning is a broken link as tools read it (issue #1561). Its JSON form is
// one entry under warnings in .alloy/build-errors.json.
type Warning struct {
	Stage  string `json:"stage"`
	Page   string `json:"page"`   // the file to edit: the page's content file, or a taxonomy page's layout
	URL    string `json:"url"`    // the page with the link
	Link   string `json:"link"`   // as the page has it
	Target string `json:"target"` // the address within the site
	Draft  bool   `json:"draft"`  // the target is a draft
}

// Describe reports err, with paths from root. Where several layers know a
// field, the innermost one, closest to the failure, wins. A layer's line,
// markup and values belong to its file, so an inner layer that names a file
// replaces them all.
func Describe(err error, root string) Report {
	r := Report{Message: err.Error()}
	var hide func(string) string
	for err != nil {
		if h, ok := err.(*hiddenError); ok {
			hide = h.hide
		}
		if e, ok := err.(*Error); ok {
			set(&r.Stage, e.Stage)
			set(&r.Hook, e.Hook)
			set(&r.Page, e.Page)
			if e.File != "" {
				r.File, r.Line, r.Markup = e.File, 0, ""
				r.Values, r.Untraced = nil, false
			}
			if e.Line > 0 {
				r.Line = e.Line
			}
			set(&r.Markup, e.Markup)
			if len(e.Values) > 0 || e.Untraced {
				r.Values, r.Untraced = e.Values, e.Untraced
			}
		}
		err = unwrap(err)
	}
	if r.File != "" && r.Line > 0 && r.Markup == "" {
		markup, ok := readLine(r.File, root, r.Line)
		if !ok {
			// Past the end of the file, so the line can't be right.
			r.Line = 0
		}
		r.Markup = markup
	}
	r.File = fromRoot(r.File, root)
	r.Page = fromRoot(r.Page, root)
	r.Values = slices.Clone(r.Values)
	for i := range r.Values {
		r.Values[i].File = fromRoot(r.Values[i].File, root)
	}
	if hide != nil {
		for _, text := range []*string{&r.Message, &r.File, &r.Page, &r.Markup} {
			*text = hide(*text)
		}
		for i := range r.Values {
			v := &r.Values[i]
			for _, text := range []*string{&v.Name, &v.File, &v.Plugin} {
				*text = hide(*text)
			}
		}
	}
	return r
}

// ValueLines returns a line for each value on the failing line that says
// where it came from, or one that says Alloy couldn't tell.
func (r Report) ValueLines() []string {
	if r.Untraced && len(r.Values) == 0 {
		return []string{"Alloy couldn't trace where the values on this line came from."}
	}
	var lines []string
	for _, v := range r.Values {
		lines = append(lines, v.String())
	}
	return lines
}

func set(field *string, value string) {
	if value != "" {
		*field = value
	}
}

// unwrap returns the error err wraps, the first one for joined errors.
func unwrap(err error) error {
	switch e := err.(type) {
	case interface{ Unwrap() error }:
		return e.Unwrap()
	case interface{ Unwrap() []error }:
		if errs := e.Unwrap(); len(errs) > 0 {
			return errs[0]
		}
	}
	return nil
}

// readLine returns line of the file at path, trimmed. ok is false when the
// file can be read but doesn't have that line.
func readLine(path, root string, line int) (text string, ok bool) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", true
	}
	lines := strings.Split(string(b), "\n")
	if line > len(lines) {
		return "", false
	}
	return strings.TrimSpace(lines[line-1]), true
}

// fromRoot returns path from root with forward slashes, or path itself when
// it isn't in root.
func fromRoot(path, root string) string {
	if filepath.IsAbs(path) && root != "" {
		if absRoot, err := filepath.Abs(root); err == nil {
			if rel, err := filepath.Rel(absRoot, path); err == nil && filepath.IsLocal(rel) {
				path = rel
			}
		}
	}
	return filepath.ToSlash(path)
}

// Details returns the lines the terminal prints under the message: the file
// and line, the page, the markup and where its values came from, each where
// it's known.
func (r Report) Details() string {
	var b strings.Builder
	if r.File != "" {
		fmt.Fprintf(&b, "\n  file:   %s", r.File)
		if r.Line > 0 {
			fmt.Fprintf(&b, ":%d", r.Line)
		}
	}
	if r.Page != "" {
		fmt.Fprintf(&b, "\n  page:   %s", r.Page)
	}
	if r.Markup != "" {
		fmt.Fprintf(&b, "\n  markup: %s", r.Markup)
	}
	for _, line := range r.ValueLines() {
		fmt.Fprintf(&b, "\n  %s", line)
	}
	return b.String()
}

// fileVersion is the version of .alloy/build-errors.json's format. A change
// that could break a reader raises it.
const fileVersion = 1

// Write writes .alloy/build-errors.json under root, with an empty list of
// errors when the build passed. It writes a temporary file and renames it, so a reader
// never sees half a file.
func Write(root string, reports []Report, warnings []Warning) error {
	if reports == nil {
		reports = []Report{}
	}
	if warnings == nil {
		warnings = []Warning{}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // markup reads as written: {{ a > b }}
	enc.SetIndent("", "  ")
	if err := enc.Encode(struct {
		Version  int       `json:"version"`
		Errors   []Report  `json:"errors"`
		Warnings []Warning `json:"warnings"`
	}{fileVersion, reports, warnings}); err != nil {
		return err
	}

	dir := filepath.Join(root, ".alloy")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "build-errors-*.json")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b.Bytes())
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, "build-errors.json"))
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
