package cmd

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/zeroedin/alloy/internal/config"
	"github.com/zeroedin/alloy/internal/server"
)

type watcherDispatchFn func(events []server.ChangeEvent, scope server.RebuildScope)

func startWatcher(cfg *config.Config, srv *server.Server, dispatch watcherDispatchFn) *fsnotify.Watcher {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		log.Printf("warning: file watcher unavailable: %v", err)
		return nil
	}

	folders := newWatchedFolders(watcher)
	watchDirs := server.WatchDirs(cfg)
	for _, dir := range watchDirs {
		absDir := dir
		if cfg.ProjectRoot != "" && !filepath.IsAbs(dir) {
			absDir = filepath.Join(cfg.ProjectRoot, dir)
		}
		if info, err := os.Stat(absDir); err == nil && info.IsDir() {
			if _, err := folders.add(filepath.Clean(absDir)); err != nil {
				log.Printf("warning: watching %s: %v", dir, err)
			}
		}
	}

	debouncer := server.NewDebouncer(
		time.Duration(srv.DebounceInterval())*time.Millisecond,
		10,
	)

	go func() {
		var pending []server.ChangeEvent
		timer := time.NewTimer(time.Duration(srv.DebounceInterval()) * time.Millisecond)
		timer.Stop()

		for {
			select {
			case event, ok := <-watcher.Events:
				if !ok {
					return
				}
				if event.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Remove|fsnotify.Rename) == 0 {
					continue
				}

				// A folder counts as a change for each file in it
				// (issue #1673).
				var paths []string
				isRemove := event.Op&(fsnotify.Remove|fsnotify.Rename) != 0
				if isRemove {
					paths = folders.remove(event.Name)
				} else if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					if event.Op&fsnotify.Create != 0 {
						if paths, err = folders.add(event.Name); err != nil {
							log.Printf("warning: watching %s: %v", event.Name, err)
						}
					}
				} else {
					folders.addFile(event.Name)
					paths = []string{event.Name}
				}
				if len(paths) == 0 {
					continue
				}
				for _, path := range paths {
					if cfg.ProjectRoot != "" {
						if r, err := filepath.Rel(cfg.ProjectRoot, path); err == nil && !strings.HasPrefix(r, "..") {
							path = r
						}
					}
					pending = append(pending, server.ChangeEvent{
						Path:       path,
						ChangeType: server.ClassifyChange(path, cfg),
						IsRemove:   isRemove,
					})
				}

				timer.Reset(time.Duration(srv.DebounceInterval()) * time.Millisecond)

			case <-timer.C:
				if len(pending) == 0 {
					continue
				}

				events := pending
				pending = nil

				events, scope := debouncer.Debounce(events)
				dispatch(events, scope)

			case err, ok := <-watcher.Errors:
				if !ok {
					return
				}
				log.Printf("watcher error: %v", err)
			}
		}
	}()

	return watcher
}
