package plugin_test

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/zeroedin/alloy/internal/plugin"
)

// ── A hook result after the time limit counts as a timeout (issue #1447) ──
// Each hook call waits in a select on its result and its deadline. When the
// hook sends just after the deadline, and the caller reaches the select
// after both, both cases are ready and Go picks one at random. Picking the
// result used a late result, or returned a late error, with no warning.
//
// The rule: a hook that finishes after its time limit has timed out. What it
// sends is dropped, the pre-hook payload carries on, and exactly one timeout
// warning is added. That holds for a late error too. A hook that finishes in
// time keeps its result, and its error still fails the build, however late
// Alloy reads it. Late means when the hook returned, not when its result was
// read. That holds for all four waits in hooks.go: RunWithTimeout,
// RunEachWithTimeout, and the batch and per-item paths of
// RunBatchWithProgress.
//
// A real build can't make both ready on demand, so the specs use a seam
// (plugin.SetBeforeHookResult) that runs just before the select: it waits
// for the deadline, then for the hook's send. Each late spec makes 50 calls;
// on the old code about half of them failed. The in-time specs make 10 calls
// with a 100ms limit, and count only calls whose result was sent before it.
//
// See PLAN.md → "Performance Safeguards" → "Timeout".
var _ = Describe("A hook result after the time limit counts as a timeout (issue #1447)", func() {
	const (
		runs  = 50
		event = plugin.OnPageRendered
	)

	BeforeEach(func() {
		// Both ready: the deadline has passed and the result is in the
		// channel before the select runs.
		DeferCleanup(plugin.SetBeforeHookResult(func(ctx context.Context, ch interface{}) {
			<-ctx.Done()
			for c := reflect.ValueOf(ch); c.Len() == 0; {
				runtime.Gosched()
			}
		}))
	})

	// late returns a hook that sends right after its deadline: a result,
	// or an error when fail is true.
	late := func(fail bool) plugin.HookFunc {
		return func(ctx context.Context, _ interface{}) (interface{}, error) {
			<-ctx.Done()
			if fail {
				return nil, errors.New("late error")
			}
			return "late", nil
		}
	}
	lateBatch := func(fail bool) plugin.BatchHookFunc {
		return func(ctx context.Context, ps []interface{}, _ plugin.BatchProgressFunc) ([]interface{}, error) {
			<-ctx.Done()
			if fail {
				return nil, errors.New("late error")
			}
			out := make([]interface{}, len(ps))
			for i := range out {
				out[i] = "late"
			}
			return out, nil
		}
	}
	newRegistry := func() *plugin.HookRegistry {
		r := plugin.NewHookRegistry()
		r.SetTimeout(1)
		return r
	}

	for _, fail := range []bool{false, true} {
		fail := fail
		what := "result"
		if fail {
			what = "error"
		}

		It("RunWithTimeout drops a late "+what+" and warns once", func() {
			for i := 0; i < runs; i++ {
				r := newRegistry()
				r.Register(event, late(fail))
				out, err := r.RunWithTimeout(event, "pre")
				Expect(err).NotTo(HaveOccurred(), "call %d", i)
				Expect(out).To(Equal("pre"), "call %d", i)
				Expect(r.Warnings()).To(HaveLen(1), "call %d", i)
			}
		})

		It("RunEachWithTimeout drops a late "+what+" and warns once", func() {
			for i := 0; i < runs; i++ {
				r := newRegistry()
				r.Register(event, late(fail))
				used := false
				err := r.RunEachWithTimeout(event,
					func(int, *plugin.HookScope) interface{} { return "pre" },
					func(int, *plugin.HookScope, interface{}) error { used = true; return nil },
				)
				Expect(err).NotTo(HaveOccurred(), "call %d", i)
				Expect(used).To(BeFalse(), "call %d: the late result was passed on", i)
				Expect(r.Warnings()).To(HaveLen(1), "call %d", i)
			}
		})

		It("a batch hook drops a late "+what+" and warns once", func() {
			for i := 0; i < runs; i++ {
				r := newRegistry()
				r.RegisterBatchWithPriority(event, late(false), lateBatch(fail), 50)
				out, err := r.RunBatchWithProgress(event, []interface{}{"pre"}, nil)
				Expect(err).NotTo(HaveOccurred(), "call %d", i)
				Expect(out).To(Equal([]interface{}{"pre"}), "call %d", i)
				Expect(r.Warnings()).To(HaveLen(1), "call %d", i)
			}
		})

		It("a per-item hook in a batch drops a late "+what+" and warns once", func() {
			for i := 0; i < runs; i++ {
				r := newRegistry()
				r.Register(event, late(fail))
				out, err := r.RunBatchWithProgress(event, []interface{}{"pre"}, nil)
				Expect(err).NotTo(HaveOccurred(), "call %d", i)
				Expect(out).To(Equal([]interface{}{"pre"}), "call %d", i)
				Expect(r.Warnings()).To(HaveLen(1), "call %d", i)
			}
		})
	}

	// A hook that returns at once, well before its limit. The seam holds the
	// read until after the deadline, so the result and the deadline are both
	// ready: the result must be kept, and an error must still fail.
	//
	// The deadline starts before the hook's goroutine runs, so a stalled
	// runner could make the hook truly return after its limit. The seam sees
	// to it that a call counts only when it saw the result in the channel
	// before the deadline. The hook is marked late or not before it sends,
	// so in a counted call it returned in time. A call that doesn't count is
	// run again.
	const inTimeRuns = 10
	early := func(fail bool) plugin.HookFunc {
		return func(_ context.Context, _ interface{}) (interface{}, error) {
			if fail {
				return nil, errors.New("early error")
			}
			return "early", nil
		}
	}
	earlyBatch := func(fail bool) plugin.BatchHookFunc {
		return func(_ context.Context, ps []interface{}, _ plugin.BatchProgressFunc) ([]interface{}, error) {
			if fail {
				return nil, errors.New("early error")
			}
			out := make([]interface{}, len(ps))
			for i := range out {
				out[i] = "early"
			}
			return out, nil
		}
	}
	slowRegistry := func() *plugin.HookRegistry {
		r := plugin.NewHookRegistry()
		r.SetTimeout(100)
		return r
	}
	// inTime makes inTimeRuns counted calls. call makes one call and returns
	// the check for it, which runs only when the call counts.
	inTime := func(call func() func(i int)) {
		GinkgoHelper()
		var counts bool
		DeferCleanup(plugin.SetBeforeHookResult(func(ctx context.Context, ch interface{}) {
			for c := reflect.ValueOf(ch); c.Len() == 0; {
				runtime.Gosched()
			}
			deadline, ok := ctx.Deadline()
			counts = ok && time.Now().Before(deadline)
			<-ctx.Done()
		}))
		for i, tries := 0, 0; i < inTimeRuns; tries++ {
			Expect(tries).To(BeNumerically("<", 10*inTimeRuns),
				"the hook kept returning after its 100ms limit: the runner is too slow")
			counts = false
			check := call()
			if counts {
				check(i)
				i++
			}
		}
	}

	It("RunWithTimeout keeps a result the hook returned in time, read after the limit", func() {
		inTime(func() func(int) {
			r := slowRegistry()
			r.Register(event, early(false))
			out, err := r.RunWithTimeout(event, "pre")
			return func(i int) {
				Expect(err).NotTo(HaveOccurred(), "call %d", i)
				Expect(out).To(Equal("early"), "call %d", i)
				Expect(r.Warnings()).To(BeEmpty(), "call %d", i)
			}
		})
	})
	It("RunWithTimeout fails on an error the hook returned in time, read after the limit", func() {
		inTime(func() func(int) {
			r := slowRegistry()
			r.Register(event, early(true))
			_, err := r.RunWithTimeout(event, "pre")
			return func(i int) {
				Expect(err).To(MatchError(ContainSubstring("early error")), "call %d", i)
			}
		})
	})
	It("RunEachWithTimeout keeps a result the hook returned in time, read after the limit", func() {
		inTime(func() func(int) {
			r := slowRegistry()
			r.Register(event, early(false))
			var got interface{}
			err := r.RunEachWithTimeout(event,
				func(int, *plugin.HookScope) interface{} { return "pre" },
				func(_ int, _ *plugin.HookScope, v interface{}) error { got = v; return nil },
			)
			return func(i int) {
				Expect(err).NotTo(HaveOccurred(), "call %d", i)
				Expect(got).To(Equal("early"), "call %d", i)
				Expect(r.Warnings()).To(BeEmpty(), "call %d", i)
			}
		})
	})
	It("RunEachWithTimeout fails on an error the hook returned in time, read after the limit", func() {
		inTime(func() func(int) {
			r := slowRegistry()
			r.Register(event, early(true))
			err := r.RunEachWithTimeout(event,
				func(int, *plugin.HookScope) interface{} { return "pre" },
				func(int, *plugin.HookScope, interface{}) error { return nil },
			)
			return func(i int) {
				Expect(err).To(MatchError(ContainSubstring("early error")), "call %d", i)
			}
		})
	})
	It("a batch hook keeps a result it returned in time, read after the limit", func() {
		inTime(func() func(int) {
			r := slowRegistry()
			r.RegisterBatchWithPriority(event, early(false), earlyBatch(false), 50)
			out, err := r.RunBatchWithProgress(event, []interface{}{"pre"}, nil)
			return func(i int) {
				Expect(err).NotTo(HaveOccurred(), "call %d", i)
				Expect(out).To(Equal([]interface{}{"early"}), "call %d", i)
				Expect(r.Warnings()).To(BeEmpty(), "call %d", i)
			}
		})
	})
	It("a batch hook fails on an error it returned in time, read after the limit", func() {
		inTime(func() func(int) {
			r := slowRegistry()
			r.RegisterBatchWithPriority(event, early(false), earlyBatch(true), 50)
			_, err := r.RunBatchWithProgress(event, []interface{}{"pre"}, nil)
			return func(i int) {
				Expect(err).To(MatchError(ContainSubstring("early error")), "call %d", i)
			}
		})
	})
	It("a per-item hook in a batch keeps a result it returned in time, read after the limit", func() {
		inTime(func() func(int) {
			r := slowRegistry()
			r.Register(event, early(false))
			out, err := r.RunBatchWithProgress(event, []interface{}{"pre"}, nil)
			return func(i int) {
				Expect(err).NotTo(HaveOccurred(), "call %d", i)
				Expect(out).To(Equal([]interface{}{"early"}), "call %d", i)
				Expect(r.Warnings()).To(BeEmpty(), "call %d", i)
			}
		})
	})
	It("a per-item hook in a batch fails on an error it returned in time, read after the limit", func() {
		inTime(func() func(int) {
			r := slowRegistry()
			r.Register(event, early(true))
			_, err := r.RunBatchWithProgress(event, []interface{}{"pre"}, nil)
			return func(i int) {
				Expect(err).To(MatchError(ContainSubstring("early error")), "call %d", i)
			}
		})
	})
})
