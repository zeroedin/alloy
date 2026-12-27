package cmd

import (
	"fmt"
	"time"

	"github.com/fsnotify/fsnotify"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// On Windows, adding or removing a watch waits until the watcher's events are
// taken. The loop that handles events does both, so when it was also the one
// to take them, a folder that came with many files stopped alloy dev and alloy
// serve from seeing any change after it (issue #1673).
var _ = Describe("The watcher's events (issue #1673)", func() {
	It("are taken while nobody handles them, and kept in order", func() {
		watcher := &fsnotify.Watcher{Events: make(chan fsnotify.Event), Errors: make(chan error)}
		events := takeEvents(watcher)

		const count = 500
		event := func(i int) fsnotify.Event {
			return fsnotify.Event{Name: fmt.Sprintf("static/%d.txt", i), Op: fsnotify.Create}
		}
		for i := range count {
			select {
			case watcher.Events <- event(i):
			case <-time.After(5 * time.Second):
				Fail(fmt.Sprintf("event %d wasn't taken", i))
			}
		}
		for i := range count {
			Eventually(events, 5*time.Second).Should(Receive(Equal(event(i))))
		}
	})
})
