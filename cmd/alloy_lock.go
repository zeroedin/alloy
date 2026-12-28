package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/spf13/cobra"
	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/pipeline"
	"github.com/zeroedin/alloy/internal/update"
	"gopkg.in/yaml.v3"
)

// alloyLockFile is at the project root, and holds one line: alloy: 0.13.0.
const alloyLockFile = "alloy.lock"

// alloyLock is a site's alloy.lock, which records the Alloy version that built
// the site (issue #1549).
type alloyLock struct {
	path    string
	version string // the running version
	update  bool   // --update-lock is given
	due     bool   // the file is to be written once a build passes
}

// addUpdateLockFlag registers --update-lock.
func addUpdateLockFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("update-lock", false, "Record this version of Alloy in alloy.lock, whatever version is there")
}

// checkAlloyLock returns an error when another version of Alloy built the
// site, unless --update-lock is given. It runs before the config is validated,
// since another version can be why a config isn't valid. Only alloy build
// writes a missing alloy.lock.
func checkAlloyLock(cmd *cobra.Command, cfg *config.Config) (*alloyLock, error) {
	l := &alloyLock{
		path:    filepath.Join(cfg.ProjectRoot, alloyLockFile),
		version: strings.TrimPrefix(Version, "v"),
	}
	l.update, _ = cmd.Flags().GetBool("update-lock")

	b, err := os.ReadFile(l.path)
	missing := errors.Is(err, fs.ErrNotExist)
	l.due = l.update || missing && cmd.Name() == "build"

	running, versionErr := semver.NewVersion(l.version)
	if versionErr != nil {
		if !missing || l.due {
			log.Printf("warning: %s isn't checked or written: this Alloy's version, %q, isn't a release number", alloyLockFile, Version)
		}
		l.due = false
		return l, nil
	}
	if missing {
		return l, nil
	}
	if err != nil {
		return nil, l.stop(cfg, fmt.Errorf("reading %s: %w", alloyLockFile, err))
	}

	var file struct {
		Alloy string `yaml:"alloy"`
	}
	err = yaml.Unmarshal(b, &file)
	locked, lockedErr := semver.NewVersion(strings.TrimPrefix(file.Alloy, "v"))
	switch {
	case err == nil && lockedErr == nil && locked.Equal(running):
		l.due = false
	case l.update:
	case err != nil || lockedErr != nil:
		return nil, l.stop(cfg, fmt.Errorf("%s doesn't name an Alloy version.\nTo record %s in it, run again with --update-lock.", alloyLockFile, l.version))
	default:
		return nil, l.stop(cfg, fmt.Errorf("This site was built with Alloy %s. You have %s.\nTo build it with %s, run again with --update-lock.\nTo use %s, see %s",
			locked, l.version, l.version, locked, update.UpgradeURL))
	}
	return l, nil
}

// stop returns err, which stops a command before the build, and writes it to
// .alloy/build-errors.json, where an empty list means that the last build
// passed.
func (l *alloyLock) stop(cfg *config.Config, err error) error {
	pipeline.WriteBuildErrors(cfg.ProjectRoot, nil, &builderr.Error{Stage: builderr.StageConfig, File: l.path, Err: err})
	return err
}

// built records the running version if it's due, now that a build has passed.
// A site can be built where its folder can't be written to, so that only fails
// the command when --update-lock asked for it.
func (l *alloyLock) built() error {
	if !l.due {
		return nil
	}
	l.due = false
	err := l.write()
	if err == nil {
		return nil
	}
	err = fmt.Errorf("the site is built, but writing %s failed: %w", alloyLockFile, err)
	if l.update {
		return err
	}
	log.Printf("warning: %v", err)
	return nil
}

// write replaces alloy.lock through a temporary file and a rename.
func (l *alloyLock) write() error {
	tmp, err := os.CreateTemp(filepath.Dir(l.path), alloyLockFile+".*.tmp")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(tmp, "alloy: %s\n", l.version)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), l.path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
