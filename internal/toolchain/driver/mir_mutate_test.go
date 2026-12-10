package driver_test

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"kigumi/internal/compiler/mir"
	mirverify "kigumi/internal/compiler/mir/verify"
	"kigumi/internal/devkit/fixture"
	"kigumi/internal/toolchain/driver"
)

var mutantBases = []string{
	"adt", "closures", "async", "async_method", "direct_aggregate", "direct_closure",
	"direct_fixed_array", "fixed_array", "generic_direct_methods", "generics",
	"mut_self_dispatch", "iface_static", "direct_adt", "conform_generic_method_dispatch", "cfnptr",
}

func fixtureFile(base string) string { return base + ".txtar" }

const (
	defaultMutantsPerBase = 600
	defaultMaxFindings    = 4
)

func analyzeFixture(t testing.TB, name string) *mir.Program {
	t.Helper()
	root, _, _, _ := loadRunFixture(t, fixturePath(t, "run/"+strings.TrimSuffix(name, ".txtar")))
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: "../../../std", Entry: "main/main.kg"})
	if err != nil {
		t.Fatal(err)
	}
	driver.LowerAll(m)
	a, err := driver.Analyze(m)
	if err != nil || a.Res.HasErrors() {
		t.Fatalf("analyze: %v", err)
	}
	return a.Prog
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return v
	}
	return def
}

type sweepStats struct {
	mutants, accepted int
	rejected          map[string]int
	focusEmit         bool
	vm                map[vmOutcome]int
}

func checkMutant(base *mir.Program, mu *mutator, seed int64, st *sweepStats, verbose func(string, ...any)) (what, finding, pin string) {
	p, what, rec := mutantOf(base, mu, seed)
	finding = checkProgram(p, mu, st, verbose)
	if finding != "" {
		pin = rec.format(p)
	}
	return what, finding, pin
}

// mutantOf draws the mutation a seed stands for. Only the discovery sweep goes by seed; a regression is pinned by the returned recipe.
func mutantOf(base *mir.Program, mu *mutator, seed int64) (*mir.Program, string, recipe) {
	p := cloneProgram(base)
	what, rec := mu.mutateRecorded(p, rand.New(rand.NewSource(seed)))
	return p, what, rec
}

func checkProgram(p *mir.Program, mu *mutator, st *sweepStats, verbose func(string, ...any)) (finding string) {
	st.mutants++
	var err error
	if f := guard("verifier", func() { err = mu.session.Run(p) }); f != "" {
		return f
	}
	if err != nil {
		rule := "?"
		if ve, ok := err.(*mirverify.Error); ok {
			rule = ve.Rule
		}
		st.rejected[rule]++
		verbose("rejected: %v", err)
		return ""
	}
	st.accepted++
	if f := emitMutant(p, mu, st.focusEmit); f != "" {
		return f
	}
	out, f := runMutant(p)
	if f == "" {
		st.vm[out]++
	}
	verbose("accepted; vm: %s", out)
	return f
}

func (st *sweepStats) String() string {
	var rules []string
	for r, n := range st.rejected {
		rules = append(rules, fmt.Sprintf("%s=%d", r, n))
	}
	sort.Strings(rules)
	var outs []string
	for o, n := range st.vm {
		outs = append(outs, fmt.Sprintf("%s=%d", o, n))
	}
	sort.Strings(outs)
	return fmt.Sprintf("%d mutants, %d accepted (vm: %s), rejected by %s", st.mutants, st.accepted, strings.Join(outs, ", "), strings.Join(rules, ", "))
}

// TestMutatedMIR sweeps a fixed count of seeds per base; an accepted mutant must
// not crash llgen or the VM. Env KIGUMI_MIR_FUZZ_: COUNT, SECONDS, FROM, MAXFINDINGS, IR, REPLAY.
func TestMutatedMIR(t *testing.T) {
	if r := os.Getenv("KIGUMI_MIR_FUZZ_REPLAY"); r != "" {
		replayMutant(t, r)
		return
	}
	count := envInt("KIGUMI_MIR_FUZZ_COUNT", defaultMutantsPerBase)
	seconds := envInt("KIGUMI_MIR_FUZZ_SECONDS", 0)
	deadline := time.Now().Add(time.Duration(seconds) * time.Second)
	from := int64(envInt("KIGUMI_MIR_FUZZ_FROM", 0))
	maxFindings := envInt("KIGUMI_MIR_FUZZ_MAXFINDINGS", defaultMaxFindings)
	var mu sync.Mutex
	for _, name := range fixture.Shards(mutantBases) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := analyzeFixture(t, fixtureFile(name))
			m := newMutator(base)
			st := &sweepStats{rejected: map[string]int{}, vm: map[vmOutcome]int{}}
			findings := 0
			for seed := from; findings < maxFindings && (st.mutants < count || time.Now().Before(deadline)); seed++ {
				if what, finding, pin := checkMutant(base, m, seed, st, func(string, ...any) {}); finding != "" {
					findings++
					t.Errorf("seed %d (%s): verifier accepted MIR the back end could not take: %s\nreplay: KIGUMI_MIR_FUZZ_REPLAY=%s:%d go test ./internal/toolchain/driver/ -run TestMutatedMIR -v\npin it in mir_mutate_regress_test.go as base %q with the recipe:\n%s", seed, what, finding, name, seed, name, pin)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			t.Logf("%s: %s", name, st)
		})
	}
}

func replayMutant(t *testing.T, spec string) {
	name, seedText, _ := strings.Cut(spec, ":")
	seed, err := strconv.ParseInt(seedText, 10, 64)
	if err != nil {
		t.Fatalf("KIGUMI_MIR_FUZZ_REPLAY wants <base>:<seed>, got %q", spec)
	}
	debug.SetTraceback("all")
	base := analyzeFixture(t, fixtureFile(name))
	st := &sweepStats{rejected: map[string]int{}, vm: map[vmOutcome]int{}}
	mu := newMutator(base)
	p, what, rec := mutantOf(base, mu, seed)
	t.Logf("mutant: %s\nrecipe:\n%s", what, rec.format(p))
	for _, d := range changedFuncs(base, p) {
		t.Logf("%s", d)
	}
	for _, d := range changedLocals(base, p) {
		t.Logf("%s", d)
	}
	finding := checkProgram(p, mu, st, func(f string, a ...any) { t.Logf(f, a...) })
	if finding != "" {
		t.Errorf("%s", finding)
	}
}

type baseSet struct {
	progs []*mir.Program
	muts  []*mutator
}

func (b *baseSet) get(t testing.TB, i int) (*mir.Program, *mutator) {
	if b.progs[i] == nil {
		b.progs[i] = analyzeFixture(t, fixtureFile(mutantBases[i]))
		b.muts[i] = newMutator(b.progs[i])
		if err := b.muts[i].session.Run(b.progs[i]); err != nil {
			t.Fatalf("base %s does not verify: %v", mutantBases[i], err)
		}
	}
	return b.progs[i], b.muts[i]
}

func isFuzzWorker() bool {
	fl := flag.Lookup("test.fuzzworker")
	return fl != nil && fl.Value.String() == "true"
}

// A worker is killed when one execution passes 10 seconds, so it analyzes every base before its first.
func FuzzMutatedMIR(f *testing.F) {
	bases := &baseSet{make([]*mir.Program, len(mutantBases)), make([]*mutator, len(mutantBases))}
	if isFuzzWorker() {
		for i := range mutantBases {
			bases.get(f, i)
		}
	}
	for seed := int64(0); seed < 8; seed++ {
		f.Add(uint8(seed), seed)
	}
	f.Fuzz(func(t *testing.T, which uint8, seed int64) {
		i := int(which) % len(mutantBases)
		base, mu := bases.get(t, i)
		st := &sweepStats{rejected: map[string]int{}, vm: map[vmOutcome]int{}, focusEmit: true}
		if what, finding, pin := checkMutant(base, mu, seed, st, func(string, ...any) {}); finding != "" {
			t.Fatalf("%s seed %d (%s): %s\nrecipe:\n%s", mutantBases[i], seed, what, finding, pin)
		}
	})
}
