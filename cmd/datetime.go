package cmd

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/zeroedin/alloy/internal/config"
)

// datetimeLayouts are the formats --datetime takes, the ones front matter
// dates take.
var datetimeLayouts = []string{
	"2006-01-02",
	"2006-01-02 15:04:05",
	time.RFC3339,
}

// addDatetimeFlag registers --datetime, which shows the site as it is at a
// given moment (issue #1554).
func addDatetimeFlag(cmd *cobra.Command) {
	cmd.Flags().String("datetime", "", "Show the site as it is at this date and time, such as 2027-03-01")
}

// applyDatetimeFlag sets cfg.Datetime from --datetime when it's given. A
// value without an offset is read in the site's time zone, so this runs
// after config.Validate has checked the zone.
func applyDatetimeFlag(cmd *cobra.Command, cfg *config.Config) error {
	if !cmd.Flags().Changed("datetime") {
		return nil
	}
	v, _ := cmd.Flags().GetString("datetime")
	loc, err := cfg.TimezoneLocation()
	if err != nil {
		return err
	}
	for _, layout := range datetimeLayouts {
		if t, err := time.ParseInLocation(layout, v, loc); err == nil {
			cfg.Datetime = t.In(loc)
			return nil
		}
	}
	return fmt.Errorf("invalid --datetime %q: use 2027-03-01, \"2027-03-01 09:00:00\" or 2027-03-01T09:00:00-07:00", v)
}
