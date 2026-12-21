package driver

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kigumi/internal/toolchain/buildgraph"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
)

// TestReproduciblePrefixMapsResolveRelativeRoot pins that a module loaded as
// "." still supplies an absolute prefix map and keeps mapped inputs absolute.
func TestReproduciblePrefixMapsResolveRelativeRoot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	compiler := internalTestCompiler()
	compiler.Cwd = root
	m := &Module{Root: ".", compiler: compiler}
	buildDir := filepath.Join(root, "build")
	maps := reproduciblePrefixMaps(m, buildDir)
	if len(maps) == 0 || maps[0].Dir != root {
		t.Fatalf("root prefix map = %+v, want Dir %q", maps, root)
	}
	flags := link.PrefixMapFlag(buildconfig.CompilerOptions{PrefixMaps: maps})
	if want := "-ffile-prefix-map=" + root + "=."; !slices.Contains(flags, want) {
		t.Fatalf("flags = %v, want %q", flags, want)
	}
	in := filepath.Join(root, "native.c")
	pinned, err := link.PinnedInput(buildconfig.CompilerOptions{Cwd: root, PrefixMaps: maps}, buildDir, in)
	if err != nil || pinned != in {
		t.Fatalf("PinnedInput = %q, %v; want absolute %q under the root map", pinned, err, in)
	}
}

// TestTranslateImportPrefixesLongestMatchIsDeterministic covers overlapping
// module prefixes: the longest matching prefix must win independent of map order.
func TestTranslateImportPrefixesLongestMatchIsDeterministic(t *testing.T) {
	t.Parallel()
	prefixes := map[string]string{
		"example.com/a":   "alias/a",
		"example.com/a/b": "alias/ab",
	}
	for i := range 200 {
		if got := TranslateImportPrefixes(prefixes, "example.com/a/b/x"); got != "alias/ab/x" {
			t.Fatalf("iteration %d: got %q, want %q", i, got, "alias/ab/x")
		}
	}
	if got := TranslateImportPrefixes(prefixes, "example.com/a/y"); got != "alias/a/y" {
		t.Fatalf("shorter prefix got %q", got)
	}
	if got := TranslateImportPrefixes(prefixes, "example.com/a"); got != "alias/a" {
		t.Fatalf("exact prefix got %q", got)
	}
	if got := TranslateImportPrefixes(prefixes, "example.com/ab"); got != "example.com/ab" {
		t.Fatalf("segment boundary was crossed: %q", got)
	}
}

// TestKeyGraphIncludesUnimportedHeaderPackages pins that a Header package
// outside an explicit entry's import closure still enters the key graph and
// changes its package key when its source changes.
func TestKeyGraphIncludesUnimportedHeaderPackages(t *testing.T) {
	t.Parallel()
	std, err := filepath.Abs("../../../std")
	if err != nil {
		t.Fatal(err)
	}
	load := func(header string) (*Module, *pkgGraph) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"hdr\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte("print \"ok\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		m, err := LoadModule(root, LoadOptions{Compiler: internalTestCompiler(), StdRoot: std, Entry: "main.kg"})
		if err != nil {
			t.Fatal(err)
		}
		gen := t.TempDir()
		if err := os.WriteFile(filepath.Join(gen, "h.kg"), []byte(header), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := m.loadPackage(gen, "c/h", "c/h", false, false); err != nil {
			t.Fatal(err)
		}
		m.Packages["c/h"].Header = true
		m.setOrder()
		g, err := m.keyGraph()
		if err != nil {
			t.Fatal(err)
		}
		return m, g
	}
	m1, g1 := load("pub fn h() -> Int {\n    1\n}\n")
	if !slices.Contains(g1.nodes, "c/h") {
		t.Fatalf("unimported Header package missing from key graph nodes: %v", g1.nodes)
	}
	m2, g2 := load("pub fn h() -> Int {\n    2\n}\n")
	std1, err := m1.stdDigest()
	if err != nil {
		t.Fatal(err)
	}
	std2, err := m2.stdDigest()
	if err != nil {
		t.Fatal(err)
	}
	k1, err := m1.packageKey(g1, "c/h", m1.cacheEnv(), std1, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	k2, err := m2.packageKey(g2, "c/h", m2.cacheEnv(), std2, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if k1 == k2 {
		t.Fatal("changing a Header package's source did not move its package key")
	}
}

// TestSettledKeyCoversUnimportedHeaderPackages pins that an unimported Header
// package gets a package record during Check and its key gates the settled
// replay, hitting when unchanged and missing when its source changes.
func TestSettledKeyCoversUnimportedHeaderPackages(t *testing.T) {
	t.Parallel()
	std, err := filepath.Abs("../../../std")
	if err != nil {
		t.Fatal(err)
	}
	load := func(cache, header string) (*Module, string) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"hdrset\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte("print \"ok\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		m, err := LoadModule(root, LoadOptions{Compiler: internalTestCompiler(), StdRoot: std, Entry: "main.kg", PackageCache: cache})
		if err != nil {
			t.Fatal(err)
		}
		gen := t.TempDir()
		path := filepath.Join(gen, "h.kg")
		if err := os.WriteFile(path, []byte(header), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := m.loadPackage(gen, "c/h", "c/h", false, false); err != nil {
			t.Fatal(err)
		}
		m.Packages["c/h"].Header = true
		m.setOrder()
		return m, path
	}
	cache := t.TempDir()
	m1, h1 := load(cache, "pub fn h() -> Int {\n    1\n}\n")
	if res, err := Check(m1); err != nil || res.HasErrors() {
		t.Fatalf("check first: %v\n%s", err, res.Render())
	}
	if _, ok := m1.settledKey(); !ok {
		t.Fatal("the unchanged Header module has no settled key after Check")
	}
	m2, _ := load(cache, "pub fn h() -> Int {\n    2\n}\n")
	if _, ok := m2.settledKey(); ok {
		t.Fatal("a changed Header source kept the settled key")
	}
	// Reloading the same header must key the same settled entry.
	original, err := os.ReadFile(h1)
	if err != nil {
		t.Fatal(err)
	}
	m3, _ := load(cache, string(original))
	if _, ok := m3.settledKey(); !ok {
		t.Fatal("an unchanged Header module lost its settled key on reload")
	}
}

// TestResultCSymbolsIncludesStaticLinkNames pins that E2218 replay data
// covers extern/export statics, not only functions.
func TestResultCSymbolsIncludesStaticLinkNames(t *testing.T) {
	t.Parallel()
	std, _ := filepath.Abs("../../../std")
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mod.kg", "Module {\n    name: \"csym\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	write("main.kg", "print \"ok\"\n")
	write("alpha/alpha.kg", "export(C) {\n    @linkName(\"probe_static\")\n    static mut a: i32 = 0\n}\n")
	write("beta/beta.kg", "export(C) {\n    @linkName(\"probe_beta_static\")\n    static mut b: i32 = 0\n}\n")
	m, err := LoadModule(root, LoadOptions{Compiler: internalTestCompiler(), StdRoot: std, AllPackages: true})
	if err != nil {
		t.Fatal(err)
	}
	res, err := Check(m)
	if err != nil {
		t.Fatal(err)
	}
	if res.HasErrors() {
		t.Fatalf("unexpected errors:\n%s", res.Render())
	}
	if got := packageCSymbols(res, "csym/alpha"); !slices.Contains(got, "probe_static") {
		t.Fatalf("packageCSymbols(alpha) = %v, want probe_static", got)
	}
	if got := unitCSymbols(res, map[string]bool{"csym/alpha": true}); !slices.Contains(got, "probe_static") {
		t.Fatalf("unitCSymbols(alpha) = %v, want probe_static", got)
	}
}

// TestPlanRecordsLoadErrors pins that plan artifact facts report a module
// load failure instead of silently returning no facts.
func TestPlanRecordsLoadErrors(t *testing.T) {
	t.Parallel()
	host := buildconfig.HostTarget()
	m := &Module{
		Root:     filepath.Join(t.TempDir(), "missing"),
		target:   host,
		compiler: buildconfig.CompilerOptions{Host: host, Cwd: t.TempDir()},
	}
	c := newPlanCache(m.compiler)
	g := &buildgraph.Graph{Artifacts: []*buildgraph.Artifact{{ID: 0, Name: "app"}}}
	facts := c.artifactFacts(&BuildProgram{Module: m}, g, []buildconfig.Target{host}, 0, "", func(int) string { return "" })
	if facts != nil {
		t.Fatalf("facts = %+v, want nil", facts)
	}
	if len(c.stats.EntryErrors) == 0 || !strings.Contains(c.stats.EntryErrors[0], "artifact app") {
		t.Fatalf("entry errors = %v, want an artifact app load error", c.stats.EntryErrors)
	}
}

// TestGraphIndexErrorsAreReported pins that malformed graph indexes return
// errors from ResolveGraph/buildOrder instead of panicking.
func TestGraphIndexErrorsAreReported(t *testing.T) {
	t.Parallel()
	if _, err := ResolveGraph(internalTestCompiler(), &buildgraph.Graph{
		ToolSteps: []buildgraph.ToolStep{{ID: 0, Tool: "x", Framework: 3}},
	}, nil); err == nil {
		t.Fatal("out-of-range framework index must be an error")
	}
	if _, err := ResolveGraph(internalTestCompiler(), &buildgraph.Graph{
		ToolSteps: []buildgraph.ToolStep{{ID: 0, Tool: "x", Inputs: []int{2}}},
	}, nil); err == nil {
		t.Fatal("out-of-range input index must be an error")
	}
	if _, err := ResolveGraph(internalTestCompiler(), &buildgraph.Graph{
		ToolSteps: []buildgraph.ToolStep{{ID: 0, Tool: "x", Outputs: []int{-1}}},
	}, nil); err == nil {
		t.Fatal("negative output index must be an error")
	}
	if _, err := buildOrder(&buildgraph.Graph{
		Artifacts: []*buildgraph.Artifact{{ID: 0, ExtraSources: []int{4}}},
	}); err == nil {
		t.Fatal("out-of-range artifact source index must be an error")
	}
	if _, err := buildOrder(&buildgraph.Graph{
		Files:     []buildgraph.FileRef{{ID: 0, Kind: "toolOutput", ProducedBy: 9}},
		ToolSteps: []buildgraph.ToolStep{{ID: 0, Inputs: []int{0}}},
	}); err == nil {
		t.Fatal("out-of-range produced-by index must be an error")
	}
	order, err := buildOrder(&buildgraph.Graph{
		Artifacts: []*buildgraph.Artifact{{ID: 0}, {ID: 0}},
	})
	if err != nil || !slices.Equal(order, []string{"a0", "a1"}) {
		t.Fatalf("order with duplicate IDs = %v, %v; want slice-indexed a0 a1", order, err)
	}
}
