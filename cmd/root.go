package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/zeroedin/alloy/internal/config"
)

// NewRootCommand creates a fresh root command tree. Tests use this
// to avoid shared state between test cases.
func NewRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "alloy",
		Short: "Alloy static site generator",
	}

	// Global persistent flags
	root.PersistentFlags().StringP("config", "c", "alloy.config.yaml", "Path to config file")
	root.PersistentFlags().StringP("output", "o", "_site", "Output directory")
	root.PersistentFlags().BoolP("verbose", "v", false, "Enable verbose output")
	root.PersistentFlags().BoolP("quiet", "q", false, "Suppress non-error output")
	root.PersistentFlags().StringP("root", "r", "", "Project root directory (overrides config file location)")
	root.PersistentFlags().Bool("no-update-check", false, "Skip the update check for this run, whatever updateCheck says")

	root.AddCommand(newBuildCommand())
	root.AddCommand(newDevCommand())
	root.AddCommand(newServeCommand())
	root.AddCommand(newInitCommand())
	root.AddCommand(newVersionCommand())
	root.AddCommand(newSchemaCommand())
	return root
}

// loadRequiredConfig locates and loads the config file for build/dev/serve.
// When --config is explicitly set, loads that exact path. Otherwise uses
// config.DetectConfigFile to search the project directory for any recognized
// extension (.yaml, .yml, .toml, .json). Returns an actionable error when
// no config file is found.
func loadRequiredConfig(cmd *cobra.Command) (*config.Config, error) {
	if cmd.Flags().Changed("config") {
		configPath, _ := cmd.Flags().GetString("config")
		cfg, err := config.LoadWithDefaults(configPath)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("config file not found: %s", configPath)
			}
			return nil, configError(projectRoot(cmd, configPath), configPath, fmt.Errorf("loading config: %w", err))
		}
		return cfg, nil
	}

	dir := "."
	if rootPath, _ := cmd.Flags().GetString("root"); rootPath != "" {
		dir = rootPath
	}
	if !filepath.IsAbs(dir) {
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
	}

	if info, statErr := os.Stat(dir); statErr != nil {
		return nil, fmt.Errorf("project directory not found: %s", dir)
	} else if !info.IsDir() {
		return nil, fmt.Errorf("project root is not a directory: %s", dir)
	}

	configPath, err := config.DetectConfigFile(dir)
	if err != nil {
		return nil, fmt.Errorf(
			"no alloy.config file found in %s (looked for alloy.config.{yaml,yml,toml,json}); "+
				"use --config to specify a config file path: %w", dir, err)
	}

	cfg, loadErr := config.LoadWithDefaults(configPath)
	if loadErr != nil {
		return nil, configError(dir, configPath, fmt.Errorf("loading config: %w", loadErr))
	}
	return cfg, nil
}

// projectRoot returns the root of the project whose config file is at path,
// for when that file can't be loaded: --root, or the folder it's in.
func projectRoot(cmd *cobra.Command, path string) string {
	if root, _ := cmd.Flags().GetString("root"); root != "" {
		return root
	}
	return filepath.Dir(path)
}

var rootCmd = NewRootCommand()

// RootCommand returns the global root command instance.
func RootCommand() *cobra.Command {
	return rootCmd
}

// Execute runs the root command.
func Execute() error {
	return rootCmd.Execute()
}
