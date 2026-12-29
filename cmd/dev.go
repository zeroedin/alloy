package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/zeroedin/alloy/internal/builderr"
	"github.com/zeroedin/alloy/internal/cache"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/fileutil"
	"github.com/zeroedin/alloy/internal/pipeline"
	"github.com/zeroedin/alloy/internal/plugin"
	"github.com/zeroedin/alloy/internal/server"
	"github.com/zeroedin/alloy/internal/validation"
)

func newDevCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dev",
		Short: "Start the development server",
		RunE: func(cmd *cobra.Command, args []string) error {
			// First, before any plugin loads, so Ctrl-C can stop a plugin
			// that runs inside alloy (issue #1474). qjs compiles QuickJS
			// once per process with the stop setting of the first runtime;
			// calling this first keeps that to one compile, instead of a
			// recompile when the setting changes.
			plugin.EnableStoppablePlugins()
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
			if err := applyDatetimeFlag(cmd, cfg); err != nil {
				return err
			}

			// Check for another running alloy instance (issue #1094)
			if warnings := server.CheckAndWarnLockfile(cfg.ProjectRoot); len(warnings) > 0 {
				for _, w := range warnings {
					fmt.Fprintf(os.Stderr, "warning: %s\n", w)
				}
			}

			noDrafts, _ := cmd.Flags().GetBool("no-drafts")
			cfg.IncludeDrafts = !noDrafts
			cfg.Dev = true
			pipeline.HideHeaderValuesInLog(cfg)

			// Set up progress reporter for all builds (initial + watcher rebuilds)
			var reporter pipeline.ProgressReporter
			if !cfg.Quiet {
				PrintBanner(cmd.OutOrStdout(), isTTY())
				if cfg.Verbose {
					reporter = pipeline.NewVerboseProgress(cmd.OutOrStdout())
				} else if isTTY() {
					reporter = pipeline.NewTTYProgress(cmd.OutOrStdout(), termWidth())
				}
			}

			initialResult, initialBuildErr := pipeline.Build(cfg, pipeline.BuildOptions{SkipSSR: true, Reporter: reporter})
			if initialBuildErr != nil {
				log.Printf("warning: initial build failed: %v", withDetails(cfg, initialBuildErr))
			} else if err := lock.built(); err != nil {
				return err
			}
			var previousCache *cache.Cache
			// A full build empties _site before it renders, so after one
			// fails most of the site is gone. Until a full build succeeds,
			// every rebuild is a full one, or a small fix would report
			// success while the rest of the site still returns 404
			// (issue #1316). The startup build counts too. So does an
			// incremental rebuild that fails while it writes: it has
			// deleted files by then (issue #1824).
			fullBuildFailed := initialBuildErr != nil
			check := &outputCheck{cfg: cfg}
			check.rebuilt(initialResult)
			// Output path claims from the last full build. The watcher recopies
			// static, asset, and passthrough files itself — BuildIncremental
			// copies none of them — so the claim set has to outlive Build() for
			// a mid-session collision to be caught (issue #1238).
			var outputClaims []validation.OutputPathEntry
			var copyOrigins map[string]string
			if initialResult != nil {
				previousCache = initialResult.Cache
				outputClaims = initialResult.OutputClaims
				copyOrigins = initialResult.CopyOrigins
			}
			if copyOrigins == nil {
				copyOrigins = map[string]string{}
			}

			srv := server.NewWithMode(cfg, server.ModeDev)
			srv.SetNoDrafts(noDrafts)

			if initialBuildErr != nil {
				srv.Overlay().SetErrors([]server.BuildError{
					overlayError(cfg, initialBuildErr, "initial build"),
				})
			}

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
				Mode:      "dev",
				StartedAt: time.Now().Format(time.RFC3339),
			}); err != nil {
				log.Printf("warning: write server lockfile: %v", err)
			}

			// Set up plugin hooks for dev server — uses the same init path as Build()
			// so WASM cache, conflict detection, and path resolution are consistent.
			registry, hooks, pluginWarnings := pipeline.DiscoverPlugins(cfg)
			// A full rebuild replaces the registry (issue #1474), so close
			// the one in use at exit, not the one loaded here. Each rebuild
			// holds rebuildMu, and closing the watcher doesn't wait for one
			// in progress, so this waits for it first. A rebuild that starts
			// after this close finds devClosed set and does nothing, so none
			// uses the closed registry or swaps in a new one.
			var rebuildMu sync.Mutex
			devClosed := false
			defer func() {
				lockRebuildAtExit(&rebuildMu)
				defer rebuildMu.Unlock()
				devClosed = true
				// A hook that ran past its timeout can still be running,
				// holding its runtime, after its rebuild ended; Close would
				// wait on it forever (issue #1474).
				plugin.StopInProcessPlugins()
				registry.Close()
			}()
			for _, w := range pluginWarnings {
				log.Printf("warning: %s", w)
			}
			for _, w := range registry.ConflictWarnings() {
				log.Printf("warning: %s", w)
			}
			if _, err := hooks.RunWithTimeout(plugin.OnDevServerStart, cfg); err != nil {
				log.Printf("warning: plugin hook onDevServerStart: %v", err)
			}
			// The hook can register filters, shortcodes and hooks; wire
			// them in before the state is built (issue #1474).
			registry.AddDevStartRegistrations(hooks)

			// Create cached pipeline state for incremental rebuilds —
			// avoids re-discovering plugins and re-creating the engine on every file change
			ps, psErr := pipeline.InitPipelineState(cfg, registry, hooks)
			if psErr != nil {
				log.Printf("warning: pipeline state init: %v", psErr)
			}
			ps.UseBuildData(initialResult)

			// The copies that a conflict still blocks. A later change can end
			// one: each batch judges them again (issue #1674).
			var conflicts []blockedCopy

			// Set up file watcher for live rebuild
			watcher := startWatcher(cfg, srv, func(events []server.ChangeEvent, rebuildScope server.RebuildScope) {
				rebuildMu.Lock()
				defer rebuildMu.Unlock()
				if devClosed {
					return
				}
				// Process onFileChanged return value for dependency-based
				// invalidation and Node bridge restart (issue #1100).
				var depInvalidPaths []string
				var needsRestart bool
				hookResult, hookErr := hooks.RunWithTimeout(plugin.OnFileChanged, events)
				if hookErr != nil {
					log.Printf("warning: plugin hook onFileChanged: %v", hookErr)
				} else if parsed := plugin.ParseFileChangedResult(hookResult); parsed != nil {
					for _, w := range parsed.Warnings {
						log.Printf("warning: onFileChanged: %s", w)
					}
					depInvalidPaths = parsed.InvalidateByDependency
					needsRestart = parsed.Restart
				}

				// Recopy static/asset/passthrough files before any rebuild decision.
				// Runs unconditionally so mixed batches (content + static) don't
				// lose static changes — BuildIncremental doesn't recopy these.
				outputDir := inProject(cfg, server.OutputDir(cfg))
				blocked := conflicts
				conflictChanged := false
				for _, ev := range events {
					srcPath := inProject(cfg, ev.Path)
					// Of any type: content/ has files that are copied, and a
					// passthrough entry for a folder above content/ or
					// layouts/ takes the files in there too.
					for _, dest := range server.CopyOutputs(ev.Path, cfg) {
						destPath := inProject(cfg, dest)
						// Whether this event may touch the destination depends on
						// who else claims it (issue #1238). A path this very file
						// already owns is not a conflict — matching is by source
						// file, not by the claim's display label, which for a
						// passthrough names the mapping rather than the file.
						source := filepath.ToSlash(ev.Path)
						claimPath := ""
						if rel, relErr := filepath.Rel(outputDir, destPath); relErr == nil {
							claimPath = filepath.ToSlash(rel)
						}
						_, clash := recopyBlockedBy(outputClaims, copyOrigins, claimPath, source)
						// More than one claim: the last rebuild reported it.
						if claimCount(outputClaims, claimPath) > 1 {
							conflictChanged = true
						}

						if ev.IsRemove {
							// Deleting a file that lost a conflict must not remove
							// the output the winning source owns — this file was
							// never the one written there.
							if clash {
								continue
							}
							if err := removeCopy(destPath, claimPath); err != nil {
								log.Printf("warning: recopy remove %s: %v", ev.Path, err)
							}
							outputClaims, copyOrigins = releaseClaim(outputClaims, copyOrigins, claimPath, source)
							continue
						}
						// A recopy must not perform a colliding write. Skip it for
						// now: a remove later in this batch may free the path, so
						// it is judged once the batch is applied (issue #1339).
						if clash {
							blocked = append(blocked, blockedCopy{srcPath: srcPath, destPath: destPath, claimPath: claimPath, source: source})
							continue
						}
						if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
							log.Printf("warning: recopy mkdir: %v", err)
							continue
						}
						if err := fileutil.CopyFile(srcPath, destPath); err != nil {
							if !errors.Is(err, fs.ErrNotExist) {
								log.Printf("warning: recopy %s: %v", ev.Path, err)
							}
							continue
						}
						// A file copied after the last build claims its path from
						// now on, so a second source added later collides with it.
						outputClaims, copyOrigins = recordClaim(outputClaims, copyOrigins, claimPath, source)
					}
				}
				// Blocked copies are judged once the whole batch is applied
				// (issue #1339). Those still blocked are judged again after
				// the rebuild when the batch has one, since a page it removes
				// may free the path; otherwise they are reported here. A
				// conflict shows in the overlay and the write is skipped; the
				// server keeps running and the next clean rebuild clears it.
				copyBlocked := func(src, dest string) bool {
					if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
						log.Printf("warning: recopy mkdir: %v", err)
						return false
					}
					if err := fileutil.CopyFile(src, dest); err != nil {
						if !errors.Is(err, fs.ErrNotExist) {
							log.Printf("warning: recopy %s: %v", src, err)
						}
						return false
					}
					return true
				}
				var stillBlocked []blockedCopy
				outputClaims, copyOrigins, stillBlocked = settleBlockedCopies(blocked, outputClaims, copyOrigins, copyBlocked)
				conflicts = stillBlocked

				// Only a rebuild can tell what's left of a conflict that a
				// rebuild reported (issue #1674).
				needsRebuild := conflictChanged
				for _, ev := range events {
					if server.RebuildScopeForChangeType(ev.ChangeType) == server.RebuildPipeline {
						needsRebuild = true
						break
					}
				}

				// Dependency invalidation from onFileChanged forces an
				// incremental rebuild even when the watcher events are
				// passthrough-only (e.g., component JS recopy). The dep
				// paths are added to changedFiles so BuildIncremental can
				// look up affected pages via the cache (issue #1100).
				if len(depInvalidPaths) > 0 {
					needsRebuild = true
				}
				// After a failed full build, any change rebuilds, whatever its
				// type, so the site comes back (issue #1316).
				if fullBuildFailed {
					needsRebuild = true
				}

				if !needsRebuild {
					// Errors from the last rebuild stay: copying a file
					// doesn't fix them. Those of a copy are judged again.
					errs := slices.DeleteFunc(srv.Overlay().Errors(), func(e server.BuildError) bool {
						return e.Stage == secretStage || isCopyConflict(e)
					})
					check.links(previousCache, outputClaims)
					srv.Overlay().SetErrors(append(append(errs, blockedCopyErrors(cfg, conflicts)...), check.errors()...))
					srv.BroadcastReload()
					return
				}

				if !cfg.Quiet {
					log.Printf("rebuilding (%d files changed)...", len(events))
				}

				hasFullRebuildChange := false
				for _, ev := range events {
					if ev.ChangeType == server.ComponentChange || ev.ChangeType == server.PluginChange {
						hasFullRebuildChange = true
						break
					}
				}

				// Restart Node bridges before rebuild when the plugin
				// requested it — clears Node's ESM module cache so
				// import()ed component definitions are re-read (issue #1100).
				// On failure, show an overlay error and skip the rebuild —
				// proceeding with stale bridges would produce wrong output.
				if needsRestart {
					if err := registry.RestartNodeRuntimes(); err != nil {
						log.Printf("warning: restarting Node bridge: %v", err)
						errs, shown := rebuildErrors(cfg, err, ps.RecheckData(cfg), "runtime restart")
						check.failed(errs)
						pipeline.WriteBuildErrors(cfg.ProjectRoot, nil, errs...)
						srv.Overlay().SetErrors(append(shown, unreportedConflicts(cfg, conflicts)...))
						srv.BroadcastReload()
						return
					}
				}

				// An incremental rebuild doesn't know the site's languages: it
				// would write pages to the wrong URLs (issue #1625).
				multilingual := len(cfg.Languages) > 0

				if fullBuildFailed || hasFullRebuildChange || multilingual || rebuildScope == server.RebuildFull {
					var claims []validation.OutputPathEntry
					if fullResult, err := pipeline.Build(cfg, pipeline.BuildOptions{SkipSSR: true, Reporter: reporter, OutputClaims: &claims}); err != nil {
						fullBuildFailed = true
						log.Printf("rebuild failed: %v", withDetails(cfg, err))
						errs, shown := rebuildErrors(cfg, err, ps.RecheckData(cfg), "rebuild")
						if len(errs) > 1 { // Build has written the first
							pipeline.WriteBuildErrors(cfg.ProjectRoot, nil, errs...)
						}
						if claims == nil { // it didn't look for conflicts
							shown = append(shown, unreportedConflicts(cfg, conflicts)...)
						} else {
							// Its error lists the conflicts that are left.
							conflicts = slices.DeleteFunc(conflicts, func(b blockedCopy) bool {
								return claimCount(claims, b.claimPath) <= 1
							})
						}
						srv.Overlay().SetErrors(shown)
					} else {
						fullBuildFailed = false
						conflicts = nil // the Build found none, and copied every file
						if err := lock.built(); err != nil {
							log.Printf("warning: %v", err)
						}
						check.rebuilt(fullResult)
						if err := srv.RefreshOutputDir(); err != nil {
							log.Printf("warning: %v", err)
						}
						if fullResult != nil && fullResult.Cache != nil {
							previousCache = fullResult.Cache
						}
						// Refresh the claim set so a conflict the author has
						// since resolved stops being reported (issue #1238).
						if fullResult != nil {
							outputClaims = fullResult.OutputClaims
							copyOrigins = fullResult.CopyOrigins
							if copyOrigins == nil {
								copyOrigins = map[string]string{}
							}
						}
						// Later incremental rebuilds use the plugins as this
						// Build loaded them, not the ones from startup: an
						// edited plugin's new code, or a plugin that was broken
						// and is fixed now (issue #1474).
						newRegistry, newHooks, newPS, reloadErr := reloadDevPlugins(cfg)
						if reloadErr != nil {
							// A failed reload is a failed rebuild: the overlay
							// shows why, and the next change runs a full rebuild
							// that loads the plugins again (issue #1474).
							fullBuildFailed = true
							reloadErr = pipeline.HideHeaderValues(cfg, reloadErr)
							log.Printf("rebuild failed: %v", withDetails(cfg, reloadErr))
							pipeline.WriteBuildErrors(cfg.ProjectRoot, check.broken, reloadErr)
							srv.Overlay().SetErrors([]server.BuildError{
								overlayError(cfg, reloadErr, "rebuild"),
							})
							srv.BroadcastReload()
							return
						}
						registry.Close()
						registry, hooks, ps = newRegistry, newHooks, newPS
						// The full Build rendered every page; drop any recovery
						// still pending in the reused state. Whether the Build
						// itself lacked folder data is in its cache (#1306, #1324).
						if ps != nil {
							ps.AfterFullBuild(cfg)
						}
						ps.UseBuildData(fullResult)
						srv.Overlay().ClearErrors()
						if !cfg.Quiet {
							log.Printf("rebuild complete")
						}
					}
				} else {
					var changedFiles []string
					for _, ev := range events {
						changedFiles = append(changedFiles, ev.Path)
					}
					for _, dp := range depInvalidPaths {
						changedFiles = append(changedFiles, filepath.ToSlash(filepath.Clean(dp)))
					}
					if ps != nil {
						// For onAfterValidation, after a data file edit.
						ps.OutputClaims = outputClaims
					}
					if incrResult, err := pipeline.BuildIncremental(cfg, nil, previousCache, changedFiles, pipeline.BuildOptions{SkipSSR: true, PipelineState: ps, Reporter: reporter}); err != nil {
						log.Printf("rebuild failed: %v", withDetails(cfg, err))
						if outputErr := (*pipeline.OutputError)(nil); errors.As(err, &outputErr) {
							fullBuildFailed = true
						}
						errs, shown := rebuildErrors(cfg, err, ps.DataError(), "rebuild")
						check.failed(errs)
						shown = append(shown, unreportedConflicts(cfg, conflicts)...)
						// A file with a leaked value is still in the output,
						// or this batch copied one.
						srv.Overlay().SetErrors(append(shown, check.errors()...))
					} else {
						if incrResult != nil && incrResult.Cache != nil {
							previousCache = incrResult.Cache
						}
						// An incremental rebuild re-checks its output path
						// claims and reports collisions without failing, so the
						// server keeps serving (issue #1238).
						var claimErrs []server.BuildError
						check.rebuilt(incrResult)
						if incrResult != nil {
							claimsBefore := outputClaims
							if incrResult.OutputClaims != nil {
								outputClaims = incrResult.OutputClaims
							} else {
								// The other claims stay as they were, since
								// which paths are free isn't known.
								outputClaims = addClaims(outputClaims, incrResult.PageClaims)
							}
							if incrResult.CopyOrigins != nil {
								originsBefore := copyOrigins
								copyOrigins = incrResult.CopyOrigins
								// A file can stop being a copy and still be
								// there, such as an HTML document that gets
								// front matter and becomes a page (issue #1825).
								for claimPath := range originsBefore {
									if _, copied := copyOrigins[claimPath]; copied || claimCount(outputClaims, claimPath) > 0 {
										continue
									}
									if err := removeCopy(filepath.Join(outputDir, filepath.FromSlash(claimPath)), claimPath); err != nil {
										log.Printf("warning: recopy remove %s: %v", claimPath, err)
									}
								}
							}
							for claimPath, source := range copiesToRestore(claimsBefore, outputClaims, copyOrigins) {
								srcPath := filepath.FromSlash(source)
								if !filepath.IsAbs(srcPath) {
									srcPath = filepath.Join(cfg.ProjectRoot, srcPath)
								}
								copyBlocked(srcPath, filepath.Join(outputDir, filepath.FromSlash(claimPath)))
							}
							for _, e := range incrResult.Errors {
								if e == nil {
									continue
								}
								// A broken data file, which the rebuild has
								// logged: the pages keep the last good data
								// (issue #1608).
								if errors.Is(e, ps.DataError()) {
									claimErrs = append(claimErrs, overlayError(cfg, e, dataStage))
									continue
								}
								log.Printf("warning: %v", e)
								claimErrs = append(claimErrs, server.BuildError{
									Message: e.Error(),
									Stage:   conflictStage,
								})
							}
						}
						// A page this batch removed may have held the path a
						// blocked copy needs. The rebuild's claims are those of
						// the final files, so the blocked copies are retried
						// against them, as a build of those files would copy
						// them (issue #1339). A path with more than one claim is
						// still a conflict: the rebuild reports it in claimErrs
						// and the copy stays skipped. Without refreshed claims
						// (claim collection failed) nothing is retried.
						if incrResult != nil && incrResult.OutputClaims != nil && len(stillBlocked) > 0 {
							var retry, reported []blockedCopy
							for _, b := range stillBlocked {
								b.reported = claimCount(outputClaims, b.claimPath) > 1
								if b.reported {
									reported = append(reported, b)
								} else {
									retry = append(retry, b)
								}
							}
							outputClaims, copyOrigins, stillBlocked = settleBlockedCopies(retry, outputClaims, copyOrigins, copyBlocked)
							conflicts = append(stillBlocked, reported...)
						}
						claimErrs = append(claimErrs, blockedCopyErrors(cfg, conflicts)...)
						claimErrs = append(claimErrs, check.errors()...)
						if len(claimErrs) > 0 {
							srv.Overlay().SetErrors(claimErrs)
						} else {
							srv.Overlay().ClearErrors()
						}
						if !cfg.Quiet {
							log.Printf("rebuild complete (incremental)")
						}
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
				if !cfg.Datetime.IsZero() {
					fmt.Fprintf(cmd.OutOrStdout(), "Showing the site as of %s\n", cfg.Datetime.Format(time.RFC3339))
				}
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
			<-sigCh

			server.RemoveLockfileIfOwned(cfg.ProjectRoot, os.Getpid())

			if !cfg.Quiet {
				fmt.Fprintln(cmd.OutOrStdout(), "\nShutting down...")
			}
			return srv.Stop()
		},
	}

	cmd.Flags().StringP("port", "p", "3000", "Port to serve on")
	addBaseURLFlag(cmd)
	addUpdateLockFlag(cmd)
	addDatetimeFlag(cmd)
	cmd.Flags().Bool("no-drafts", false, "Exclude draft content")
	cmd.Flags().Bool("refetch", false, "Bypass fetch cache")

	return cmd
}

// The stages of errors that don't fail a rebuild. A copied file can cause the
// first two without one.
const (
	conflictStage = "output path conflict"
	secretStage   = "output check"
	dataStage     = "data files"
)

// rebuildErrors returns err, which failed a rebuild at stage, and how the
// overlay shows it. When a data file was broken before and still is, that
// error, dataErr, comes after it: fixing err doesn't fix the file
// (issue #1608).
func rebuildErrors(cfg *config.Config, err, dataErr error, stage string) ([]error, []server.BuildError) {
	err, dataErr = pipeline.HideHeaderValues(cfg, err), pipeline.HideHeaderValues(cfg, dataErr)
	errs, shown := []error{err}, []server.BuildError{overlayError(cfg, err, stage)}
	isDataErr := builderr.Describe(err, cfg.ProjectRoot).Stage == builderr.StageData
	if dataErr != nil && !isDataErr {
		errs = append(errs, dataErr)
		shown = append(shown, overlayError(cfg, dataErr, dataStage))
	}
	return errs, shown
}

// outputCheck looks for the values that sources send in their headers in the
// output, after a copy or a rebuild that isn't a full build, which checks it
// itself (issue #1559). After a copy it checks the links again too: the copied
// file can be what one points to (issue #1561).
type outputCheck struct {
	cfg *config.Config
	// rebuildErrs are the errors of the last rebuild. When the check finds a
	// value, .alloy/build-errors.json lists that after them (issue #1542).
	rebuildErrs []error
	listed      bool // the file lists a value the last check found

	linksChecked bool               // the last rebuild didn't fail
	broken       []builderr.Warning // the broken links in the file
}

// rebuilt records the result of a rebuild that didn't fail.
func (c *outputCheck) rebuilt(r *pipeline.BuildResult) {
	c.failed(nil)
	if r != nil {
		c.rebuildErrs, c.linksChecked, c.broken = r.Errors, true, r.BrokenLinks
	}
}

// failed records the errors of a rebuild that failed, and so checked no links.
func (c *outputCheck) failed(errs []error) {
	c.rebuildErrs, c.linksChecked, c.broken = errs, false, nil
}

// links checks the links after a copy, in the pages of the last rebuild, which
// last holds. claims are the site's output paths as they are now.
func (c *outputCheck) links(last *cache.Cache, claims []validation.OutputPathEntry) {
	if !c.linksChecked {
		return
	}
	broken := pipeline.CheckLinks(c.cfg, last, claims)
	if slices.Equal(broken, c.broken) {
		return
	}
	c.broken = broken
	pipeline.WriteBuildErrors(c.cfg.ProjectRoot, broken, c.rebuildErrs...)
	pipeline.LogBrokenLinks(broken)
}

// errors checks the output, keeps .alloy/build-errors.json up to date with
// what it finds, and returns it for the overlay.
func (c *outputCheck) errors() []server.BuildError {
	err := pipeline.CheckOutput(c.cfg)
	if err != nil || c.listed {
		pipeline.WriteBuildErrors(c.cfg.ProjectRoot, c.broken, append(slices.Clone(c.rebuildErrs), err)...)
	}
	c.listed = err != nil
	if err == nil {
		return nil
	}
	log.Printf("rebuild failed: %v", err)
	return []server.BuildError{{Message: err.Error(), Stage: secretStage}}
}

// blockedCopy is a watcher recopy that another source's claim blocked when
// its event was applied. It is judged again once the whole batch is applied
// (issue #1339).
type blockedCopy struct {
	srcPath, destPath, claimPath, source string
	existing                             string // the claim still blocking it, set by settleBlockedCopies
	logged                               string // the message last logged for it
	reported                             bool   // the last rebuild's errors have the conflict
}

// settleBlockedCopies judges the copies a batch blocked once the whole batch
// is applied, as a build of the final files would (issue #1339): a remove
// later in the batch may have freed a path. A copy whose source file no
// longer exists is dropped, whoever owns the path. One whose path is now
// free is written and claimed. The rest are returned, with the claim that
// still blocks them, as the batch's conflicts. One pass is enough: a remove
// only frees paths, and the copies written here claim only their own.
func settleBlockedCopies(blocked []blockedCopy, claims []validation.OutputPathEntry, origins map[string]string, copyFile func(src, dest string) bool) ([]validation.OutputPathEntry, map[string]string, []blockedCopy) {
	var still []blockedCopy
	seen := make(map[string]bool, len(blocked))
	for _, b := range blocked {
		key := b.source + "\x00" + b.claimPath
		if seen[key] {
			continue
		}
		seen[key] = true
		if _, err := os.Stat(b.srcPath); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if existing, clash := recopyBlockedBy(claims, origins, b.claimPath, b.source); clash {
			b.existing = existing
			still = append(still, b)
			continue
		}
		if copyFile(b.srcPath, b.destPath) {
			claims, origins = recordClaim(claims, origins, b.claimPath, b.source)
		}
	}
	return claims, origins, still
}

// blockedCopyErrors returns the copies still blocked as overlay errors, other
// than those the last rebuild reported, and logs each one once. The write
// stays skipped, and the server keeps running.
func blockedCopyErrors(cfg *config.Config, still []blockedCopy) []server.BuildError {
	var errs []server.BuildError
	for i, b := range still {
		if b.reported {
			continue
		}
		msg := fmt.Sprintf("output path conflict: %s is claimed by %s and %s — skipping copy",
			b.claimPath, b.existing, b.source)
		if b.logged != msg {
			log.Printf("warning: %s", msg)
			still[i].logged = msg
		}
		errs = append(errs, overlayError(cfg, &builderr.Error{File: b.source, Err: errors.New(msg)}, conflictStage))
	}
	return errs
}

// unreportedConflicts returns every copy still blocked, after a rebuild that
// failed before it looked for conflicts.
func unreportedConflicts(cfg *config.Config, still []blockedCopy) []server.BuildError {
	for i := range still {
		still[i].reported = false
	}
	return blockedCopyErrors(cfg, still)
}

// isCopyConflict reports whether e is from blockedCopyErrors. A conflict from a
// rebuild has no file.
func isCopyConflict(e server.BuildError) bool {
	return e.Stage == conflictStage && e.FilePath != ""
}

// copiesToRestore returns the copied files, by output path, that a rebuild
// ended a conflict of: more than one claim names the path in before, and only
// the file's in now. The path still has what the other source wrote there, such
// as a page (issue #1783).
func copiesToRestore(before, now []validation.OutputPathEntry, origins map[string]string) map[string]string {
	claims := make(map[string]int, len(before))
	for _, c := range before {
		claims[c.Path]++
	}
	restore := map[string]string{}
	for path, n := range claims {
		if source, copied := origins[path]; copied && n > 1 && claimCount(now, path) == 1 {
			restore[path] = source
		}
	}
	return restore
}

// claimCount returns how many claims name relPath.
func claimCount(claims []validation.OutputPathEntry, relPath string) int {
	n := 0
	for _, c := range claims {
		if c.Path == relPath {
			n++
		}
	}
	return n
}

// recopyBlockedBy reports the claim that prevents source from writing relPath,
// or ok=false when the write is allowed. A path whose recorded origin is this
// same source file is the file's own claim, not a collision — origins are
// matched rather than display labels, because a passthrough claim is labelled
// with its mapping ("passthrough \"vendor-css\" → \"css\"") while the watcher
// reports the individual file that changed. Its own claim lets it write only
// while no other source claims the path: after a rebuild that reported a
// conflict, the origin can name this file while a page claims the path too, and
// the write would replace the page.
func recopyBlockedBy(claims []validation.OutputPathEntry, origins map[string]string, relPath, source string) (string, bool) {
	if relPath == "" {
		return "", false
	}
	own := false
	if origin, ok := origins[relPath]; ok && origin == source {
		if claimCount(claims, relPath) <= 1 {
			return "", false
		}
		own = true
	}
	for _, c := range claims {
		if c.Path == relPath && !(own && c.Source == source) {
			return c.Source, true
		}
	}
	return "", false
}

// recordClaim registers a path written by a watcher recopy, so a second source
// appearing later is detected as a collision rather than silently overwriting.
func recordClaim(claims []validation.OutputPathEntry, origins map[string]string, relPath, source string) ([]validation.OutputPathEntry, map[string]string) {
	if relPath == "" {
		return claims, origins
	}
	if origin, ok := origins[relPath]; ok && origin == source {
		return claims, origins
	}
	origins[relPath] = source
	for _, c := range claims {
		if c.Path == relPath {
			return claims, origins
		}
	}
	return append(claims, validation.OutputPathEntry{Path: relPath, Source: source}), origins
}

// addClaims returns claims with those of more that it doesn't have yet.
func addClaims(claims, more []validation.OutputPathEntry) []validation.OutputPathEntry {
	known := make(map[validation.OutputPathEntry]bool, len(claims))
	for _, c := range claims {
		known[c] = true
	}
	for _, c := range more {
		if !known[c] {
			claims = append(claims, c)
		}
	}
	return claims
}

// releaseClaim drops the claim a removed source held, so a different source may
// legitimately take that path afterwards.
func releaseClaim(claims []validation.OutputPathEntry, origins map[string]string, relPath, source string) ([]validation.OutputPathEntry, map[string]string) {
	if relPath == "" {
		return claims, origins
	}
	if origin, ok := origins[relPath]; !ok || origin != source {
		return claims, origins
	}
	delete(origins, relPath)
	// The origin check proved this source owns the path. Its claim is dropped
	// by path, because a passthrough claim is labelled with its mapping, not
	// with the file.
	kept := claims[:0]
	for _, c := range claims {
		if c.Path == relPath {
			continue
		}
		kept = append(kept, c)
	}
	return kept, origins
}

// reloadDevPlugins loads the plugins again after a full rebuild and builds
// a pipeline state with them, so alloy dev's incremental rebuilds use the
// plugins as last loaded (issue #1474). The caller swaps them in and closes
// the registry they replace, with its Node processes. The reloaded plugins
// get onDevServerStart, as at startup. If a plugin fails to load or the
// state can't be built, it closes the new registry and returns the error,
// and the caller treats it as a failed rebuild.
func reloadDevPlugins(cfg *config.Config) (*plugin.Registry, *plugin.HookRegistry, *pipeline.PipelineState, error) {
	// The full Build that came before already logged these warnings.
	newRegistry, newHooks, _ := pipeline.DiscoverPlugins(cfg)
	if errs := newRegistry.LoadErrors(); len(errs) > 0 {
		newRegistry.Close()
		return nil, nil, nil, fmt.Errorf("reloading plugins: %w", errors.Join(errs...))
	}
	// Each copy of a plugin dev loads gets onDevServerStart once, so a
	// reloaded plugin starts from the same state as at startup. It runs
	// before the state is built, as at startup, so a filter or shortcode
	// the hook registers reaches the new template engine.
	if _, err := newHooks.RunWithTimeout(plugin.OnDevServerStart, cfg); err != nil {
		log.Printf("warning: plugin hook onDevServerStart: %v", err)
	}
	newRegistry.AddDevStartRegistrations(newHooks)
	newPS, err := pipeline.InitPipelineState(cfg, newRegistry, newHooks)
	if err != nil {
		newRegistry.Close()
		return nil, nil, nil, fmt.Errorf("reloading plugins: %w", err)
	}
	return newRegistry, newHooks, newPS, nil
}

// lockRebuildAtExit takes the rebuild lock when alloy dev exits. A rebuild
// in progress holds it, and one stuck on a plugin load that never finishes
// would hold it forever, so if the lock isn't free within a second, it
// stops every plugin: it stops each Node bridge, and the plugin code
// running inside alloy, on QuickJS or as a .wasm plugin. The stuck load
// then returns an error. The rebuild goes on to the next plugin, whose load
// can start a bridge and get stuck too, so it stops the bridges again every
// 100ms until the rebuild ends and the lock frees (issue #1474).
func lockRebuildAtExit(mu *sync.Mutex) {
	locked := make(chan struct{})
	go func() {
		mu.Lock()
		close(locked)
	}()
	select {
	case <-locked:
		return
	case <-time.After(time.Second):
	}
	plugin.StopInProcessPlugins()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		plugin.StopAllNodeBridges()
		select {
		case <-locked:
			return
		case <-tick.C:
		}
	}
}
