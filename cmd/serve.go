package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/cobra"
	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/cache"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/pipeline"
	"github.com/zeroedin/alloy/internal/server"
	"github.com/zeroedin/alloy/internal/validation"
)

func newServeCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Build and serve the production site",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadRequiredConfig(cmd)
			if err != nil {
				return err
			}

			// Apply CLI flag overrides
			flags := make(map[string]interface{})
			if cmd.Flags().Changed("output") {
				v, _ := cmd.Flags().GetString("output")
				flags["output"] = v
			}
			if cmd.Flags().Changed("verbose") {
				v, _ := cmd.Flags().GetBool("verbose")
				flags["verbose"] = v
			}
			if cmd.Flags().Changed("quiet") {
				v, _ := cmd.Flags().GetBool("quiet")
				flags["quiet"] = v
			}
			if cmd.Flags().Changed("refetch") {
				v, _ := cmd.Flags().GetBool("refetch")
				flags["refetch"] = v
			}
			if cmd.Flags().Changed("root") {
				v, _ := cmd.Flags().GetString("root")
				flags["root"] = v
			}
			if len(flags) > 0 {
				config.MergeFlags(cfg, flags)
			}

			lock, err := checkAlloyLock(cmd, cfg)
			if err != nil {
				return err
			}
			if err := config.Validate(cfg); err != nil {
				return configError(cfg.ProjectRoot, cfg.File, err)
			}
			if err := applyBaseURLFlag(cmd, cfg); err != nil {
				return err
			}

			// Check for another running alloy instance (issue #1094)
			if warnings := server.CheckAndWarnLockfile(cfg.ProjectRoot); len(warnings) > 0 {
				for _, w := range warnings {
					fmt.Fprintf(os.Stderr, "warning: %s\n", w)
				}
			}

			// Production server always excludes drafts
			cfg.IncludeDrafts = false

			// Set up progress reporter for build
			var reporter pipeline.ProgressReporter
			if !cfg.Quiet {
				PrintBanner(cmd.OutOrStdout(), isTTY())
				if cfg.Verbose {
					reporter = pipeline.NewVerboseProgress(cmd.OutOrStdout())
				} else if isTTY() {
					reporter = pipeline.NewTTYProgress(cmd.OutOrStdout(), termWidth())
				}
			}

			// Run the full build pipeline (same as alloy build)
			// Its output path claims are kept so a watcher recopy can check a
			// destination before writing it (issue #1238).
			var outputClaims []validation.OutputPathEntry
			var broken []builderr.Warning
			var lastBuild *cache.Cache // has each page's links
			copyOrigins := map[string]string{}
			buildResult, err := pipeline.Build(cfg, pipeline.BuildOptions{Reporter: reporter})
			if err != nil {
				return withDetails(cfg, fmt.Errorf("build failed: %w", err))
			}
			if err := lock.built(); err != nil {
				return err
			}
			if buildResult != nil {
				outputClaims, broken = buildResult.OutputClaims, buildResult.BrokenLinks
				lastBuild = buildResult.Cache
				if buildResult.CopyOrigins != nil {
					copyOrigins = buildResult.CopyOrigins
				}
			}

			srv := server.NewWithMode(cfg, server.ModePreview)

			portStr, _ := cmd.Flags().GetString("port")
			port, err := strconv.Atoi(portStr)
			if err != nil {
				return fmt.Errorf("invalid port %q: %w", portStr, err)
			}

			actualPort, err := srv.StartWithPortFallback(port, 10)
			if err != nil {
				return err
			}

			// Write server lockfile after successful start (issue #1094)
			if err := server.WriteLockfile(cfg.ProjectRoot, server.LockfileInfo{
				PID:       os.Getpid(),
				Port:      actualPort,
				Mode:      "serve",
				StartedAt: time.Now().Format(time.RFC3339),
			}); err != nil {
				log.Printf("warning: write server lockfile: %v", err)
			}

			// alloy serve fails like alloy build (issue #1318): an error that
			// fails a build stops the server instead of leaving it up over an
			// emptied _site. The watcher hands the first one to the main
			// goroutine, which shuts down and returns it, so it exits 1.
			buildErrCh := make(chan error, 1)
			var stopping atomic.Bool
			fail := func(err error) {
				if stopping.CompareAndSwap(false, true) {
					buildErrCh <- err
				}
			}

			// Set up file watcher for live rebuild
			var watcher *fsnotify.Watcher
			watcher = startWatcher(cfg, srv, func(events []server.ChangeEvent, _ server.RebuildScope) {
				if stopping.Load() {
					return
				}
				if !cfg.Quiet {
					log.Printf("rebuilding (%d files changed)...", len(events))
				}

				needsRebuild := false
				// Copies blocked by another source's claim are collected across
				// the whole batch and judged once it is applied (issue #1339).
				var blocked []blockedCopy
				for _, ev := range events {
					switch ev.ChangeType {
					case server.ContentChange, server.LayoutChange, server.DataChange, server.ComponentChange, server.PluginChange:
						needsRebuild = true
					case server.AssetChange, server.StaticChange:
						outputClaims = copyChangedFileToOutput(ev, cfg, outputClaims, copyOrigins, &blocked)
					case server.PassthroughChange:
						if dest, err := server.RecopyPassthroughFile(ev.Path, cfg); err == nil {
							srcPath := ev.Path
							// Claims are keyed by the path inside the output
							// folder, but dest starts with that folder.
							outputDir := cfg.Build.Output
							if outputDir == "" {
								outputDir = "_site"
							}
							destRel, relErr := filepath.Rel(outputDir, dest)
							if relErr != nil {
								log.Printf("warning: passthrough recopy: %v", relErr)
								continue
							}
							if cfg.ProjectRoot != "" {
								srcPath = filepath.Join(cfg.ProjectRoot, ev.Path)
								dest = filepath.Join(cfg.ProjectRoot, dest)
							}
							outputClaims = applyRecopy(ev, srcPath, dest, destRel, cfg, outputClaims, copyOrigins, &blocked)
						}
					}
				}
				// Only the conflicts still there once the whole batch is
				// applied count, as a build of the final files would see them
				// (issue #1339). They are checked against the previous build's
				// claims, so when the batch also rebuilds, that build decides
				// instead: a page deleted in the same batch as a static file
				// takes its path doesn't stop the server.
				var stillBlocked []blockedCopy
				outputClaims, copyOrigins, stillBlocked = settleBlockedCopies(blocked, outputClaims, copyOrigins, func(src, dest string) bool {
					return copyFileToPath(src, dest, cfg)
				})
				if len(stillBlocked) > 0 && !needsRebuild {
					msgs := make([]string, len(stillBlocked))
					for i, b := range stillBlocked {
						msgs[i] = fmt.Sprintf("output path conflict: %s is claimed by %s and %s", b.claimPath, b.existing, b.source)
					}
					fail(errors.New(strings.Join(msgs, "\n")))
					return
				}

				if needsRebuild {
					if rebuilt, err := pipeline.Build(cfg, pipeline.BuildOptions{Reporter: reporter}); err != nil {
						fail(fmt.Errorf("rebuild failed: %w", err))
						return
					} else {
						if err := srv.RefreshOutputDir(); err != nil {
							log.Printf("warning: %v", err)
						}
						if rebuilt != nil {
							outputClaims, broken = rebuilt.OutputClaims, rebuilt.BrokenLinks
							lastBuild = rebuilt.Cache
							copyOrigins = map[string]string{}
							if rebuilt.CopyOrigins != nil {
								copyOrigins = rebuilt.CopyOrigins
							}
						}
						if !cfg.Quiet {
							log.Printf("rebuild complete")
						}
					}
				} else {
					// A build checks both of these itself. A copied file can
					// have a value that a source sends in its headers (issue
					// #1559), and a link can go to a file that's gone or new
					// now (issue #1684).
					links := pipeline.CheckLinks(cfg, lastBuild, outputClaims)
					changed := !slices.Equal(links, broken)
					broken = links
					err := pipeline.CheckOutput(cfg)
					if err == nil {
						err = pipeline.FailOnBrokenLinks(cfg, broken)
					}
					if changed || err != nil {
						pipeline.WriteBuildErrors(cfg.ProjectRoot, broken, err)
					}
					if err != nil {
						fail(err)
						return
					}
					if changed {
						pipeline.LogBrokenLinks(broken)
					}
				}

				srv.BroadcastReload()
			})
			if watcher != nil {
				defer watcher.Close()
			}

			// Changes are watched now, so every one after this line shows (issue
			// #1715).
			if !cfg.Quiet {
				fmt.Fprintf(cmd.OutOrStdout(), "Serving at http://localhost:%d\n", actualPort)
				// --no-update-check turns the check off for this run,
				// whatever updateCheck says (issue #1552).
				noUpdateCheck, _ := cmd.Flags().GetBool("no-update-check")
				if cfg.UpdateCheckValue() && !noUpdateCheck {
					maybeNotifyUpdate(cmd.OutOrStdout(), Version)
				}
			}

			sigCh := make(chan os.Signal, 1)
			signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
			var buildErr error
			select {
			case <-sigCh:
			case buildErr = <-buildErrCh:
			}

			server.RemoveLockfileIfOwned(cfg.ProjectRoot, os.Getpid())

			if buildErr != nil {
				if err := srv.Stop(); err != nil {
					log.Printf("warning: stopping server: %v", err)
				}
				return withDetails(cfg, buildErr)
			}
			if !cfg.Quiet {
				fmt.Fprintln(cmd.OutOrStdout(), "\nShutting down...")
			}
			return srv.Stop()
		},
	}

	cmd.Flags().StringP("port", "p", "3000", "Port to serve on")
	addBaseURLFlag(cmd)
	addUpdateLockFlag(cmd)
	cmd.Flags().Bool("refetch", false, "Bypass fetch cache")

	return cmd
}

func copyChangedFileToOutput(ev server.ChangeEvent, cfg *config.Config, claims []validation.OutputPathEntry, origins map[string]string, blocked *[]blockedCopy) []validation.OutputPathEntry {
	relPath := ev.Path
	outputDir := cfg.Build.Output
	if outputDir == "" {
		outputDir = "_site"
	}

	changeType := server.ClassifyChange(relPath, cfg)
	var sourceDir string
	switch changeType {
	case server.StaticChange:
		sourceDir = cfg.Structure.Static
		if sourceDir == "" {
			sourceDir = "static"
		}
	case server.AssetChange:
		sourceDir = cfg.Structure.Assets
		if sourceDir == "" {
			sourceDir = "assets"
		}
	default:
		return claims
	}

	destRel, err := filepath.Rel(sourceDir, relPath)
	if err != nil {
		log.Printf("warning: computing relative path for %s: %v", relPath, err)
		return claims
	}

	srcPath := relPath
	if cfg.ProjectRoot != "" {
		srcPath = filepath.Join(cfg.ProjectRoot, relPath)
	}
	destPath := filepath.Join(outputDir, destRel)
	if cfg.ProjectRoot != "" {
		destPath = filepath.Join(cfg.ProjectRoot, destPath)
	}
	return applyRecopy(ev, srcPath, destPath, destRel, cfg, claims, origins, blocked)
}

// applyRecopy performs one watcher-driven copy or removal, subject to output
// path claims (issue #1238). A destination another source owns is left alone
// and added to blocked, to be judged once the whole batch is applied (issue
// #1339); a destination this file owns is copied and its claim kept current.
func applyRecopy(ev server.ChangeEvent, srcPath, destPath, destRel string, cfg *config.Config, claims []validation.OutputPathEntry, origins map[string]string, blocked *[]blockedCopy) []validation.OutputPathEntry {
	claimPath := filepath.ToSlash(filepath.Clean(destRel))
	source := filepath.ToSlash(ev.Path)

	isBlocked := false
	if origin, owned := origins[claimPath]; !owned || origin != source {
		for _, c := range claims {
			if c.Path == claimPath {
				isBlocked = true
				break
			}
		}
	}

	if ev.IsRemove {
		// A source that lost a conflict never wrote this path, so deleting it
		// must not remove the owning source's output.
		if isBlocked {
			return claims
		}
		if err := removeCopy(destPath, claimPath); err != nil {
			log.Printf("warning: recopy remove %s: %v", ev.Path, err)
		}
		if origin, owned := origins[claimPath]; owned && origin == source {
			delete(origins, claimPath)
			// Ownership is proved by origin, so the claim is dropped by path:
			// a passthrough claim is labelled with its mapping, not the file.
			kept := claims[:0]
			for _, c := range claims {
				if c.Path == claimPath {
					continue
				}
				kept = append(kept, c)
			}
			claims = kept
		}
		return claims
	}

	// Skip the write for now: a remove later in the batch may free the
	// path, so the copy is judged once the batch is applied (issue #1339).
	if isBlocked {
		if blocked != nil {
			*blocked = append(*blocked, blockedCopy{srcPath: srcPath, destPath: destPath, claimPath: claimPath, source: source})
		}
		return claims
	}

	if !copyFileToPath(srcPath, destPath, cfg) {
		return claims // the file isn't there for a link to go to (issue #1684)
	}
	if _, owned := origins[claimPath]; !owned {
		origins[claimPath] = source
		claims = append(claims, validation.OutputPathEntry{Path: claimPath, Source: source})
	}
	return claims
}

// copyFileToPath copies src to dest and reports whether it did.
func copyFileToPath(src, dest string, cfg *config.Config) bool {
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		log.Printf("warning: creating directory for %s: %v", dest, err)
		return false
	}
	srcFile, err := os.Open(src)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("warning: opening %s: %v", src, err)
		}
		return false
	}
	defer srcFile.Close()
	destFile, err := os.Create(dest)
	if err != nil {
		log.Printf("warning: creating %s: %v", dest, err)
		return false
	}
	defer destFile.Close()
	if _, err := io.Copy(destFile, srcFile); err != nil {
		log.Printf("warning: copying %s to %s: %v", src, dest, err)
		return false
	}
	return true
}

// removeCopy removes the file at destPath, and each folder that this leaves
// empty, so that a file can take the name of a folder that's gone. claimPath
// is where destPath is in the output folder.
func removeCopy(destPath, claimPath string) error {
	if err := os.Remove(destPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	for folder := path.Dir(claimPath); folder != "."; folder = path.Dir(folder) {
		destPath = filepath.Dir(destPath)
		if os.Remove(destPath) != nil {
			break // it has other files
		}
	}
	return nil
}
