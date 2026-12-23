package driver_test

import (
	"testing"
)

// wantAllocFree checks the inferred allocation summary of the module's own functions by name.
func wantAllocFree(t *testing.T, src string, want map[string]bool) {
	t.Helper()
	a := analyzeModule(t, src, false, 0)
	if a.Res.HasErrors() {
		t.Fatalf("unexpected errors:\n%s", a.Res.Render())
	}
	for name, free := range want {
		if got := a.Res.Summary(mainFn(t, a.Res, name)).Noalloc; got != free {
			t.Errorf("%s allocation-free = %v, want %v", name, got, free)
		}
	}
}

func TestConstStoreThroughALentRecordStaysAllocFree(t *testing.T) {
	t.Parallel()
	wantAllocFree(t, "type Counter = { pub mut hits Int }\n\nfn reset(w: &mut Counter) {\n    w.hits = 0\n}\n\nfn bump(w: &mut Counter) {\n    w.hits = w.hits + 1\n}\n\nfn main() -> Void! {\n    let mut c = Counter { hits: 1 }\n    reset(&mut c)\n    bump(&mut c)\n}\n", map[string]bool{"reset": true, "bump": false})
}
