package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/zeroedin/alloy/internal/config"
)

// addBaseURLFlag registers --base-url, which overrides baseURL for one run
// (issue #1555).
func addBaseURLFlag(cmd *cobra.Command) {
	cmd.Flags().String("base-url", "", "Override baseURL for this run")
}

// applyBaseURLFlag sets cfg.BaseURL from --base-url when it's given. It runs
// after config.Validate, so a config without baseURL still fails: the option
// overrides baseURL, it doesn't stand in for it. The value follows the config
// key's rules.
func applyBaseURLFlag(cmd *cobra.Command, cfg *config.Config) error {
	if !cmd.Flags().Changed("base-url") {
		return nil
	}
	v, _ := cmd.Flags().GetString("base-url")
	if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
		return fmt.Errorf("invalid --base-url %q: must start with http:// or https://", v)
	}
	cfg.BaseURL = v
	return nil
}
