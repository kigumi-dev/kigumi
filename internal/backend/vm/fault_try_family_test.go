package vm_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"kigumi/internal/backend/vm"
	mirbuild "kigumi/internal/compiler/mir/build"
	mirplan "kigumi/internal/compiler/mir/plan"
	devfixture "kigumi/internal/devkit/fixture"
)

// A refused allocation inside a try* call returns Err, and the Err run frees everything the unfaulted run does: the same live-object count at exit.
// Runs share the global live counters, so only the checking and planning go in parallel.
func TestFaultInjectionTryFamilyLeavesNothingLive(t *testing.T) {
	files, err := devfixture.Corpus("../../..", "oom")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 20 {
		t.Fatalf("found %d programs", len(files))
	}
	quiesce()
	var tracked sync.Mutex
	for _, path := range devfixture.ShardPaths(files) {
		name := strings.TrimSuffix(filepath.Base(path), ".kg")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			res := checkSource(t, string(src))
			if res.HasErrors() {
				t.Fatal(res.Render())
			}
			prog := mirbuild.Program(res)
			plans := []mirplan.Transform{{Name: "plan-rc", Run: mirplan.RC}, {Name: "specialize", Run: mirplan.Specialize}, {Name: "elide-rc", Run: mirplan.ElideRC}, {Name: "plan-direct", Run: mirplan.PlanDirect}}
			if err := mirplan.Apply(prog, plans...); err != nil {
				t.Fatal(err)
			}
			tracked.Lock()
			defer tracked.Unlock()
			run := func(failAt int64) (stdout string, live int64) {
				var out, errOut bytes.Buffer
				vm.TrackLive(true)
				defer vm.TrackLive(false)
				if _, err := vm.RunReleasing(prog, vm.Options{FaultInjectAt: failAt, FaultArmOnEprint: true, Cwd: t.TempDir()}, &out, &errOut, func() {}); err != nil {
					t.Fatalf("N=%d: %v", failAt, err)
				}
				return out.String(), vm.LiveObjects()
			}
			baseOut, baseLive := run(0)
			if baseOut != "" {
				t.Fatalf("the unfaulted run printed %q", baseOut)
			}
			sawErr := false
			for n := int64(1); n <= 40; n++ {
				out, live := run(n)
				if out != "err\n" {
					continue
				}
				sawErr = true
				if live != baseLive {
					t.Errorf("N=%d: %d objects live after the Err return, %d without a fault", n, live, baseLive)
				}
			}
			if !sawErr && !tryFamilyNoAlloc[name] {
				t.Error("no fault tick produced an Err")
			}
		})
	}
}

// tryFamilyNoAlloc names the fixtures whose success path allocates nothing on the VM, so no tick can refuse.
var tryFamilyNoAlloc = map[string]bool{"map_set_existing_key": true, "map_set_existing_key_twice": true, "alloc_wrap": true, "alloc_wrap_twice": true, "shared_get": true, "shared_get_twice": true}
