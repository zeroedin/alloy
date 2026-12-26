package cmd

import (
	"log"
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

	folders := newWatchedFolders(watcher, cfg.ProjectRoot, server.WatchDirs(cfg))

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
				changed, removed := folders.change(event)
				if len(changed)+len(removed) == 0 {
					continue
				}
				for i, path := range append(removed, changed...) {
					path = folders.rel(path)
					pending = append(pending, server.ChangeEvent{
						Path:       path,
						ChangeType: server.ClassifyChange(path, cfg),
						IsRemove:   i < len(removed),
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
