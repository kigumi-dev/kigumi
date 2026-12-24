package sem_test

import (
	"encoding/json"
	"fmt"
	mathrand "math/rand"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	devfixture "kigumi/internal/devkit/fixture"
	"kigumi/internal/toolchain/contract/schema"
)

var bodyOrderSubset = regexp.MustCompile(`field|witness|callback|late|bridge|poison|ref_cell|iface|summary|lease|capture|nested|forward`)

// bodyOrderSeeds are fixed so a failure reproduces.
var bodyOrderSeeds = []int64{1, 2, 3, 4, 5, 6}

func stdFirst(r *sem.Result, ids []sem.EntityID) []sem.EntityID {
	out := slices.Clone(ids)
	slices.SortStableFunc(out, func(a, b sem.EntityID) int {
		switch {
		case r.IsStdEntity(a) == r.IsStdEntity(b):
			return 0
		case r.IsStdEntity(a):
			return -1
		}
		return 1
	})
	return out
}

// stdFirstShuffled checks std in id order, then the user bodies in a seeded random order.
func stdFirstShuffled(seed int64) func(*sem.Result, []sem.EntityID) []sem.EntityID {
	return func(r *sem.Result, ids []sem.EntityID) []sem.EntityID {
		out := stdFirst(r, ids)
		n := len(out) - len(slices.DeleteFunc(slices.Clone(out), func(id sem.EntityID) bool { return !r.IsStdEntity(id) }))
		user := out[n:]
		mathrand.New(mathrand.NewSource(seed)).Shuffle(len(user), func(i, j int) { user[i], user[j] = user[j], user[i] })
		return out
	}
}

// outcome is what a check reports, keyed by source position so it does not depend on entity ids.
func outcome(res *sem.Result) string {
	var sb strings.Builder
	sb.WriteString(res.Render())
	var rows []string
	for i := 1; i < len(res.Entities); i++ {
		id := sem.EntityID(i)
		e := res.Entity(id)
		if e.Kind != sem.EntFn || e.File == 0 {
			continue
		}
		if _, minted := res.InstanceOf(id); minted {
			continue
		}
		op, _ := json.Marshal(res.OpSummaryOf(id))
		rows = append(rows, fmt.Sprintf("%s %s:%d %+v %s", res.Packages[e.Pkg].Path, res.Files[e.File].Tree.File.Name, e.Node, res.Summary(id), op))
	}
	slices.Sort(rows)
	sb.WriteString(strings.Join(rows, "\n"))
	return sb.String()
}

// The order bodies are checked in must not change the diagnostics or the summaries.
func TestBodyOrderIndependent(t *testing.T) {
	files, err := devfixture.Corpus("../../..", "sem")
	if err != nil {
		t.Fatal(err)
	}
	var matched []string
	for _, path := range files {
		if bodyOrderSubset.MatchString(filepath.Base(path)) {
			matched = append(matched, path)
		}
	}
	if len(matched) < 100 {
		t.Fatalf("only %d sem fixtures have a name matching %q, want at least 100", len(matched), bodyOrderSubset)
	}
	step := max(1, len(matched)/100)
	var picked []string
	for i := 0; i < len(matched); i += step {
		picked = append(picked, matched[i])
	}
	picked = devfixture.ShardPaths(picked)
	for _, path := range picked {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			fx := parseFixture(t, path)
			if fx.opt("stage", "sem") == "driver" || fx.opt("mir", "") == "planned" {
				t.Skip("not checked by the plain sem pipeline")
			}
			base := sem.CheckWith(buildModule(t, fx), schema.GenerateDerive)
			for memo, n := range base.VarKeyedMemos() {
				t.Logf("var-keyed %s entries: %d", memo, n)
			}
			want := outcome(base)
			orders := map[string]func(*sem.Result, []sem.EntityID) []sem.EntityID{"std first": stdFirst}
			for _, seed := range bodyOrderSeeds {
				orders[fmt.Sprintf("std first, user shuffled (seed %d)", seed)] = stdFirstShuffled(seed)
			}
			for name, order := range orders {
				mod := buildModule(t, fx)
				mod.SetBodyOrder(order)
				res := sem.CheckWith(mod, schema.GenerateDerive)
				if got := outcome(res); got != want {
					t.Errorf("%s changes the outcome:\n%s", name, firstDifference(want, got))
				}
			}
		})
	}
}

func firstDifference(want, got string) string {
	if os.Getenv("BODY_ORDER_FULL") != "" {
		return "--- today\n" + want + "\n--- new\n" + got
	}
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < min(len(w), len(g)); i++ {
		if w[i] != g[i] {
			return "today: " + w[i] + "\nnew:   " + g[i]
		}
	}
	return fmt.Sprintf("lengths %d and %d", len(w), len(g))
}

// W1b relies on the default order checking user bodies in entity-id order.
func TestBodyWorkListIsIDOrder(t *testing.T) {
	t.Parallel()
	fx := parseFixture(t, semFixture(t, "async_root_bridge_closure"))
	mod := buildModule(t, fx)
	var seen []sem.EntityID
	mod.SetBodyOrder(func(_ *sem.Result, ids []sem.EntityID) []sem.EntityID {
		seen = slices.Clone(ids)
		return ids
	})
	sem.CheckWith(mod, schema.GenerateDerive)
	if len(seen) == 0 || !slices.IsSorted(seen) {
		t.Fatalf("the body work-list is not in entity-id order (%d bodies)", len(seen))
	}
}
