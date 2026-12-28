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

	changes := takeEvents(watcher)
	folders := newWatchedFolders(watcher, cfg.ProjectRoot, server.WatchDirs(cfg), server.UnwatchedDirs(cfg))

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
			case event, ok := <-changes:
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
			}
		}
	}()

	return watcher
}

// takeEvents returns watcher's events, and logs its errors. It takes them as
// soon as they come: on Windows, watching a folder or leaving it waits until
// they're taken, so the loop that does so for an event can't take them itself.
func takeEvents(watcher *fsnotify.Watcher) <-chan fsnotify.Event {
	events := make(chan fsnotify.Event)
	go func() {
		defer close(events)
		var queue []fsnotify.Event
		for {
			var out chan<- fsnotify.Event // nil, so never ready, without an event
			var first fsnotify.Event
			if len(queue) > 0 {
				out, first = events, queue[0]
			}
			select {
			case event, ok := <-watcher.Events:
				if !ok {
					return
				}
				queue = append(queue, event)
			case out <- first:
				queue = queue[1:]
			case err, ok := <-watcher.Errors:
				if !ok {
					return
				}
				log.Printf("watcher error: %v", err)
			}
		}
	}()
	return events
}
