package main

import (
	"os"
	// Alloy carries its own time zone database, so a site's timezone works
	// on a machine without one (issue #1553).
	_ "time/tzdata"

	"github.com/zeroedin/alloy/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
