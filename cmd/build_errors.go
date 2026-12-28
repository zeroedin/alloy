package cmd

import (
	"path/filepath"
	"strings"

	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/pipeline"
	"github.com/zeroedin/alloy/internal/server"
)

// detailedError is a build error as the terminal prints it: the message,
// then the file and line, the page, the markup and where its values came from
// on their own lines, where they're known (issues #1542, #1543).
type detailedError struct {
	err     error
	details string
}

func (e *detailedError) Error() string {
	// A plugin's error ends with its stack trace and a line break.
	return strings.TrimRight(e.err.Error(), "\n") + e.details
}

func (e *detailedError) Unwrap() error { return e.err }

// withDetails returns err with what's known about the failure under its
// message.
func withDetails(cfg *config.Config, err error) error {
	return withDetailsFrom(cfg.ProjectRoot, err)
}

func withDetailsFrom(root string, err error) error {
	if err == nil {
		return nil
	}
	details := builderr.Describe(err, root).Details()
	if details == "" {
		return err
	}
	return &detailedError{err: err, details: details}
}

// configError returns err, a failure to load the config file or an invalid
// value in it, with that file under its message. It stops a command before
// the build, so this writes .alloy/build-errors.json: an empty list there
// means the last build passed (issue #1542).
func configError(root, file string, err error) error {
	if abs, absErr := filepath.Abs(file); absErr == nil {
		file = abs
	}
	err = &builderr.Error{Stage: builderr.StageConfig, File: file, Err: err}
	pipeline.WriteBuildErrors(root, nil, err)
	return withDetailsFrom(root, err)
}

// overlayError returns err as alloy dev's overlay shows it, without the values
// that sources send in their headers (issue #1777).
func overlayError(cfg *config.Config, err error, stage string) server.BuildError {
	r := builderr.Describe(pipeline.HideHeaderValues(cfg, err), cfg.ProjectRoot)
	return server.BuildError{
		FilePath: r.File,
		Line:     r.Line,
		Page:     r.Page,
		Message:  r.Message,
		Stage:    stage,
		Snippet:  r.Markup,
		Values:   r.ValueLines(),
	}
}
