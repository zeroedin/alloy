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
	Err    error
}

func (e *Error) Error() string { return e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }

// Report is a build failure as tools read it. Its JSON form is one entry in
// .alloy/build-errors.json. Paths are from the project root, with forward
// slashes. A field that isn't known is left out.
type Report struct {
	Stage   string `json:"stage,omitempty"`
	Hook    string `json:"hook,omitempty"`
	Message string `json:"message"`
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Page    string `json:"page,omitempty"`
	Markup  string `json:"markup,omitempty"`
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
// field, the innermost one, closest to the failure, wins. A layer's line and
// markup belong to its file, so an inner layer that names a file replaces
// all three.
func Describe(err error, root string) Report {
	r := Report{Message: err.Error()}
	for err != nil {
		if e, ok := err.(*Error); ok {
			set(&r.Stage, e.Stage)
			set(&r.Hook, e.Hook)
			set(&r.Page, e.Page)
			if e.File != "" {
				r.File, r.Line, r.Markup = e.File, 0, ""
			}
			if e.Line > 0 {
				r.Line = e.Line
			}
			set(&r.Markup, e.Markup)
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
	return r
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
// and line, the page and the markup, each where it's known.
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
