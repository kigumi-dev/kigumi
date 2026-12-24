package ops_test

import (
	"fmt"
	"go/format"
	"os"
	"sort"
	"strings"
	"testing"

	"kigumi/internal/compiler/mir/ops"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/devkit/semfixture"
)

const (
	allocFreeFile = "../../sem/alloc_free_bodiless.go"
	opFactsFile   = "../../sem/op_facts_bodiless.go"
)

var factConst = map[string]string{
	"release": "FactRelease", "block": "FactBlock", "suspend": "FactSuspend", "panic": "FactPanic",
	"io": "FactIO", "sync": "FactSync", "spawn": "FactSpawn",
}

// factRowOf resolves a std key to its `facts` row the way allocFactOf resolves its allocation fact.
func factRowOf(key string) (ops.FactRow, bool) {
	if id, ok := ops.StdOpFor(key); ok && int(id) < len(ops.Registry.Ops) {
		return ops.Registry.Ops[id].Facts, true
	}
	for _, g := range ops.Registry.Bodiless {
		for _, k := range g.Keys {
			if k == key {
				return g.Facts, true
			}
		}
		for _, p := range g.Prefixes {
			if strings.HasPrefix(key, p) {
				return g.Facts, true
			}
		}
	}
	return ops.FactRow{}, false
}

// allocFactOf resolves a std key the way the backends do: an op first, then a bodiless group.
func allocFactOf(key string) (ops.AllocFact, bool) {
	if id, ok := ops.StdOpFor(key); ok && int(id) < len(ops.Registry.Ops) {
		return ops.Registry.Ops[id].Alloc, true
	}
	for _, g := range ops.Registry.Bodiless {
		for _, k := range g.Keys {
			if k == key {
				return g.Alloc, true
			}
		}
		for _, p := range g.Prefixes {
			if strings.HasPrefix(key, p) {
				return g.Alloc, true
			}
		}
	}
	return ops.AllocUnset, false
}

// Every bodiless std primitive (not a requirement, not a foreign `extern` declaration) needs a registry entry with a reviewed
// `alloc` line; the sem table of allocation-free ones is generated from those lines.
func TestEveryBodilessStdFnHasAnAllocFact(t *testing.T) {
	res := sem.CheckWith(&sem.Module{Packages: semfixture.LoadStd(t, "../../../../std")}, nil)
	var free, explicit []string
	rows := map[string]ops.FactRow{}
	for id := range res.Entities {
		e := res.Entity(sem.EntityID(id))
		if e.Kind != sem.EntFn || !res.Packages[e.Pkg].Std || res.Fn(sem.EntityID(id)).Body != 0 {
			continue
		}
		if res.Fn(sem.EntityID(id)).Abi != "" || res.Entity(e.Parent).Kind == sem.EntInterface {
			continue
		}
		key := ops.StdKey(res, sem.EntityID(id), true)
		fact, _ := allocFactOf(key)
		if row, _ := factRowOf(key); !row.Set {
			t.Errorf("%s has no `facts` line in stdops.reg", key)
		} else {
			rows[key] = row
		}
		switch fact {
		case ops.AllocUnset:
			t.Errorf("%s has no registry op or bodiless group with an `alloc none|may` line in stdops.reg", key)
		case ops.AllocNone, ops.AllocCopy:
			free = append(free, key)
		case ops.AllocExplicit:
			explicit = append(explicit, key)
		}
	}
	sort.Strings(free)
	free = dedupe(free)
	sort.Strings(explicit)
	explicit = dedupe(explicit)
	var b strings.Builder
	b.WriteString("package sem\n\n// Generated from the `alloc none` lines of internal/compiler/mir/ops/stdops.reg by TestEveryBodilessStdFnHasAnAllocFact; do not edit.\n")
	b.WriteString("// allocFreeBodiless lists the bodiless std fns whose runtime implementation never calls the allocator.\nvar allocFreeBodiless = map[string]bool{\n")
	for _, k := range free {
		fmt.Fprintf(&b, "\t%q: true,\n", k)
	}
	b.WriteString("}\n\n// explicitAllocBodiless lists the bodiless std fns that allocate only through an allocator they are handed.\nvar explicitAllocBodiless = map[string]bool{\n")
	for _, k := range explicit {
		fmt.Fprintf(&b, "\t%q: true,\n", k)
	}
	b.WriteString("}\n\nfunc (r *Result) bodilessAllocFree(id EntityID) bool {\n\treturn r.Packages[r.Entities[id].Pkg].Std && allocFreeBodiless[r.stdKey(id)]\n}\n\nfunc (r *Result) bodilessAllocExplicit(id EntityID) bool {\n\treturn r.Packages[r.Entities[id].Pkg].Std && explicitAllocBodiless[r.stdKey(id)]\n}\n")
	src, err := format.Source([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	checkGenerated(t, allocFreeFile, src)
	checkGenerated(t, opFactsFile, opFactsSource(t, rows))
}

func opFactsSource(t *testing.T, rows map[string]ops.FactRow) []byte {
	keys := make([]string, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("package sem\n\n// Generated from the `facts` lines of internal/compiler/mir/ops/stdops.reg by TestEveryBodilessStdFnHasAnAllocFact; do not edit.\n")
	b.WriteString("// bodilessOpFacts lists, per bodiless std fn, the operations besides allocation it may perform.\nvar bodilessOpFacts = map[string][]OpFact{\n")
	for _, k := range keys {
		var cs []string
		for _, w := range rows[k].Words {
			cs = append(cs, factConst[w])
		}
		fmt.Fprintf(&b, "\t%q: {%s},\n", k, strings.Join(cs, ", "))
	}
	b.WriteString("}\n")
	src, err := format.Source([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func checkGenerated(t *testing.T, file string, src []byte) {
	t.Helper()
	if os.Getenv("UPDATE") != "" {
		if err := os.WriteFile(file, src, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(file)
	if err != nil || string(got) != string(src) {
		t.Fatalf("%s is stale; run UPDATE=1 go test ./internal/compiler/mir/ops -run TestEveryBodilessStdFnHasAnAllocFact", file)
	}
}

func dedupe(s []string) []string {
	out := s[:0]
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
		}
	}
	return out
}
