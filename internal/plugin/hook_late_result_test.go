package plugin_test

import (
	"context"
	"errors"
	"reflect"
	"runtime"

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
// The rule: once the time limit has passed, anything the hook sends is
// dropped. The pre-hook payload carries on, and exactly one timeout warning
// is added. That holds for a late error too, and for all four waits in
// hooks.go: RunWithTimeout, RunEachWithTimeout, and the batch and per-item
// paths of RunBatchWithProgress.
//
// A real build can't make both ready on demand, so the specs use a seam
// (plugin.SetBeforeHookResult) that runs just before the select: it waits
// for the deadline, then for the hook's send. Each spec makes 50 calls; on
// the old code about half of them failed.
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
})
