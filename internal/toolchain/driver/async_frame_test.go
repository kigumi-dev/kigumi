package driver_test

import (
	"testing"

	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

func asyncFunc(t *testing.T, p *mir.Program, name string) *midir.Func {
	t.Helper()
	for _, f := range p.Funcs {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("no function %q in the program", name)
	return nil
}

// A frame holds what a resume reads and nothing else, and the cleanup list
// of a suspension point names what an abandoned frame releases.
func TestAsyncFramePlan(t *testing.T) {
	t.Parallel()
	p := analyzeFixture(t, "async_cancel_await.txtar")
	w := asyncFunc(t, p, "main.worker")
	if !w.Async || w.Suspends != 1 {
		t.Fatalf("worker: async=%v suspends=%d, want an async body with one suspension point", w.Async, w.Suspends)
	}
	if w.Frame == 0 || len(w.Cleanup) != 2 {
		t.Fatalf("worker: frame=%d cleanup=%d, want slots and one cleanup list per suspension point", w.Frame, len(w.Cleanup))
	}
	named := map[string]bool{}
	for _, l := range w.Cleanup[1] {
		named[w.Locals[l].Name] = true
	}
	if !named["first"] || !named["second"] {
		t.Fatalf("worker cleanup at the await = %v, want both resources", named)
	}
	for i, l := range w.Locals {
		if w.Slot[i] >= 0 && w.Slot[i] >= w.Frame {
			t.Fatalf("local %s has slot %d outside a frame of %d", l.Name, w.Slot[i], w.Frame)
		}
	}
}

func TestAsyncMobility(t *testing.T) {
	t.Parallel()
	p := analyzeFixture(t, "async_cancel_await.txtar")
	bound := p.R.Fn(asyncFunc(t, p, "main.worker").Ent)
	if bound.Mobility != sem.MobilityExecutorBound || bound.BoundBy == "" {
		t.Fatalf("worker: mobility=%v boundBy=%q, want executor-bound with the type that pins it", bound.Mobility, bound.BoundBy)
	}
	q := analyzeFixture(t, "async_await_shapes.txtar")
	free := q.R.Fn(asyncFunc(t, q, "main.loopSum").Ent)
	if free.Mobility != sem.MobilityMigratable || free.BoundBy != "" {
		t.Fatalf("loopSum: mobility=%v boundBy=%q, want migratable", free.Mobility, free.BoundBy)
	}
}

// A body with no suspension point still hands its parameters over at spawn
// and its result back at the await, so a resource in either place pins it.
func TestAsyncMobilityInitialFrameAndResult(t *testing.T) {
	t.Parallel()
	p := analyzeFixture(t, "async_thread_resource_frame.txtar")
	for _, name := range []string{"main.takes", "main.gives"} {
		info := p.R.Fn(asyncFunc(t, p, name).Ent)
		if info.Mobility != sem.MobilityExecutorBound || info.BoundBy != "Res" {
			t.Errorf("%s: mobility=%v boundBy=%q, want executor-bound by Res", name, info.Mobility, info.BoundBy)
		}
	}
}

// An awaited operand parks in the awaiter's frame, so an executor-bound body
// awaited directly pins its awaiter; one reached through a Task does not.
func TestAsyncMobilityFollowsAwaitedOperand(t *testing.T) {
	t.Parallel()
	p := analyzeFixture(t, "async_thread_drop.txtar")
	free := p.R.Fn(asyncFunc(t, p, "main.chain").Ent)
	if free.Mobility != sem.MobilityMigratable {
		t.Errorf("chain: mobility=%v boundBy=%q, want migratable", free.Mobility, free.BoundBy)
	}
	q := analyzeFixture(t, "async_thread_bound_await.txtar")
	direct := q.R.Fn(asyncFunc(t, q, "main.direct").Ent)
	if direct.Mobility != sem.MobilityExecutorBound || direct.BoundBy != "Res" {
		t.Errorf("direct: mobility=%v boundBy=%q, want executor-bound by Res", direct.Mobility, direct.BoundBy)
	}
	viaTask := q.R.Fn(asyncFunc(t, q, "main.viaTask").Ent)
	if viaTask.Mobility != sem.MobilityMigratable {
		t.Errorf("viaTask: mobility=%v boundBy=%q, want migratable", viaTask.Mobility, viaTask.BoundBy)
	}
}

// Executor is Send, so a body holding one can be handed to another executor.
func TestAsyncMobilityExecutorIsMigratable(t *testing.T) {
	t.Parallel()
	p := analyzeFixture(t, "async_thread_handoff.txtar")
	root := p.R.Fn(asyncFunc(t, p, "main.root").Ent)
	if root.Mobility != sem.MobilityMigratable || root.BoundBy != "" {
		t.Errorf("root: mobility=%v boundBy=%q, want migratable", root.Mobility, root.BoundBy)
	}
}

func TestAsyncPanicDropPlan(t *testing.T) {
	t.Parallel()
	p := analyzeFixture(t, "async_task_panic_unwind.txtar")
	for fn, want := range map[string][]string{
		"main.inner": {"r", "t", "v", "n"},
		"main.boom":  {"r", "v"},
		"main.root":  {"a", "b", "x"},
	} {
		f := asyncFunc(t, p, fn)
		got := map[string]bool{}
		for _, l := range f.PanicDrop {
			loc := f.Locals[l]
			if loc.Ent == 0 || f.Slot[l] < 0 {
				t.Errorf("%s: panic drop lists %s, want only named locals with a frame slot", fn, loc.Name)
			}
			got[loc.Name] = true
		}
		for _, name := range want {
			if !got[name] {
				t.Errorf("%s: panic drop = %v, missing %s", fn, got, name)
			}
		}
	}
}
