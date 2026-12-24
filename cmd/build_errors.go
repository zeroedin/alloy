package cmd

import (
	"strings"

	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/server"
)

// detailedError is a build error as the terminal prints it: the message,
// then the file and line, the page and the markup on their own lines, where
// they're known (issue #1542).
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
	if err == nil {
		return nil
	}
	details := builderr.Describe(err, cfg.ProjectRoot).Details()
	if details == "" {
		return err
	}
	return &detailedError{err: err, details: details}
}

// overlayError returns err as alloy dev's overlay shows it.
func overlayError(cfg *config.Config, err error, stage string) server.BuildError {
	r := builderr.Describe(err, cfg.ProjectRoot)
	return server.BuildError{
		FilePath: r.File,
		Line:     r.Line,
		Page:     r.Page,
		Message:  r.Message,
		Stage:    stage,
		Snippet:  r.Markup,
	}
}
