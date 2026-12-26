package cmd

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/content"
)

// newSchemaCommand makes alloy schema, which prints the JSON Schemas for the
// installed version (issue #1548).
func newSchemaCommand() *cobra.Command {
	return &cobra.Command{
		Use:       "schema <config|front-matter>",
		Short:     "Print the JSON Schema for the config file or front matter",
		Long:      "Print the JSON Schema for the config file or for front matter, for this version of Alloy.\nEditors use it to complete and check both.",
		Example:   "  alloy schema config > alloy.config.schema.json",
		ValidArgs: []string{"config", "front-matter"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return errors.New("name one schema to print: config or front-matter")
			}
			switch args[0] {
			case "config":
				return config.Schema(Version).Write(cmd.OutOrStdout())
			case "front-matter":
				return content.FrontMatterSchema(Version).Write(cmd.OutOrStdout())
			}
			return fmt.Errorf("unknown schema %q: use config or front-matter", args[0])
		},
	}
}
