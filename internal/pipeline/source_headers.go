package pipeline

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/fetch"
)

// sourceHeaders holds what a source sends, with its variables replaced. It's
// made right before the requests and kept nowhere (issue #1559).
type sourceHeaders struct {
	headers   []fetch.Header
	variables []fetch.Variable
	missing   bool // alloy dev only: a variable isn't set, so there's no request
}

// expandSourceHeaders reads the environment variables that the headers of
// rest and graphql sources name, before any request is sent. A missing one
// is an error, and in alloy dev only a warning. So that no value is sent in
// the clear, a header with a variable needs https, except to this machine.
func expandSourceHeaders(cfg *config.Config) (map[string]sourceHeaders, error) {
	expanded := make(map[string]sourceHeaders, len(cfg.Sources))
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(cfg.Sources)) {
		src := cfg.Sources[name]
		if !sendsHeaders(src) {
			continue
		}
		headers, variables, err := fetch.ExpandHeaders(src.Headers, os.LookupEnv)
		var missing fetch.MissingVariables
		isMissing := errors.As(err, &missing)
		url := src.URL
		if src.Type == "graphql" {
			url = src.Endpoint
		}
		if (len(variables) > 0 || isMissing) && fetch.Unencrypted(url) {
			err, isMissing = fmt.Errorf("a header with an environment variable can't be sent to %s, which isn't encrypted: use https://", url), false
		}
		if isMissing && cfg.Dev {
			log.Printf("warning: source %q has no data: %v", name, err)
			expanded[name] = sourceHeaders{missing: true}
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("source %q: %w", name, err))
		}
		expanded[name] = sourceHeaders{headers: headers, variables: variables}
	}
	return expanded, errors.Join(errs...)
}

// sendsHeaders reports whether src is of a type that sends its headers.
func sendsHeaders(src *config.SourceConfig) bool {
	return src != nil && len(src.Headers) > 0 && (src.Type == "rest" || src.Type == "graphql")
}

// headerVariables returns the environment variables that sources send in their
// headers, with their values as they are now.
func headerVariables(cfg *config.Config) []fetch.Variable {
	var variables []fetch.Variable
	for _, src := range cfg.Sources {
		if !sendsHeaders(src) {
			continue
		}
		_, used, _ := fetch.ExpandHeaders(src.Headers, os.LookupEnv)
		variables = append(variables, used...)
	}
	return variables
}

// HideHeaderValues returns err with ${NAME} in place of the value of a variable
// that a source sends in its headers, wherever err is shown: a service can send
// a key back, and a page's URL or a plugin's message can have it (issue #1777).
func HideHeaderValues(cfg *config.Config, err error) error {
	variables := headerVariables(cfg)
	if len(variables) == 0 {
		return err
	}
	return builderr.Hide(err, func(text string) string { return fetch.RedactText(text, variables) })
}

// HideHeaderValuesInLog does the same for every line that's logged from now on,
// the warnings among them.
func HideHeaderValuesInLog(cfg *config.Config) {
	if variables := headerVariables(cfg); len(variables) > 0 {
		log.SetOutput(&hidingWriter{log.Writer(), variables})
	}
}

// hidingWriter writes to out, with ${NAME} in place of each variable's value.
// log gives it one whole message at a time.
type hidingWriter struct {
	out       io.Writer
	variables []fetch.Variable
}

func (w *hidingWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(w.out, fetch.RedactText(string(p), w.variables)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// secretForm is one way the value of a variable can be written in a file.
type secretForm struct {
	variable string
	text     []byte
}

// CheckOutput returns an error when a file in the output has the value of an
// environment variable that a source sends in its headers: a service can
// send a key back in its reply, for a page to print (issue #1559). A file's
// path counts too. The error names the files and the variables, and never
// shows a value. Without such a variable, no file is read.
func CheckOutput(cfg *config.Config) error {
	variables := headerVariables(cfg)
	var forms []secretForm
	for _, v := range variables {
		for _, form := range v.Forms() {
			forms = append(forms, secretForm{v.Name, []byte(form)})
		}
	}
	if len(forms) == 0 {
		return nil
	}

	longest := 0
	for _, form := range forms {
		longest = max(longest, len(form.text))
	}
	buf := make([]byte, longest+1<<20)
	files := make(map[string][]string) // by variable
	output := os.DirFS(resolveDir(cfg.ProjectRoot, cfg.Build.Output))
	err := fs.WalkDir(output, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		found, err := secretsIn(output, path, forms, buf, longest)
		for _, variable := range found {
			files[variable] = append(files[variable], path)
		}
		return err
	})
	if err != nil {
		return fetch.Redact(fmt.Errorf("checking the output for the values of source headers: %w", err), variables)
	}

	var errs []error
	for _, variable := range slices.Sorted(maps.Keys(files)) {
		const listed = 5
		in, more := files[variable], ""
		if len(in) > listed {
			in, more = in[:listed], fmt.Sprintf(" and %d more", len(in)-listed)
		}
		errs = append(errs, fmt.Errorf("the output has the value of the environment variable %s, which a source sends in its headers, in %s%s", variable, strings.Join(in, ", "), more))
	}
	return fetch.Redact(errors.Join(errs...), variables)
}

// secretsIn returns the variables whose value is in a file or its path, each
// once. It reads the file into buf in pieces, as a copied one can be of any
// size. longest is the length of the longest form.
func secretsIn(fsys fs.FS, path string, forms []secretForm, buf []byte, longest int) ([]string, error) {
	f, err := fsys.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var found []string
	look := func(in []byte) {
		for _, form := range forms {
			if !slices.Contains(found, form.variable) && bytes.Contains(in, form.text) {
				found = append(found, form.variable)
			}
		}
	}
	look([]byte(path))
	kept := 0 // the end of the last piece, as a value can cross into the next
	for {
		n, err := io.ReadFull(f, buf[kept:])
		piece := buf[:kept+n]
		look(piece)
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return found, nil
		}
		if err != nil {
			return found, err
		}
		kept = copy(buf, piece[len(piece)-longest:])
	}
}
