package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/devkit/fixture"
	"kigumi/internal/toolchain/driver"
)

func loadWith(t *testing.T, src string, mutate func(*driver.LoadOptions)) *driver.Module {
	t.Helper()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"unit\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
	opts := driver.LoadOptions{Compiler: testCompiler(), StdRoot: stdRoot(t)}
	if mutate != nil {
		mutate(&opts)
	}
	m, err := driver.LoadModule(root, opts)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Modules over the same std share one checked std unit, and report what a module with its own std parse reports.
func TestModulesShareTheStdUnit(t *testing.T) {
	programs := []string{
		"fn main() {\n    let xs = Array.of(1, 2)\n    print \"${xs.len()}\"\n}\n",
		"fn main() {\n    let n: Int = \"no\"\n    print \"${n}\"\n}\n",
		"fn main() {\n    print \"${Array.of(1).get(5).unwrap()}\"\n}\n",
	}
	_, builds0 := sem.StdUnitStats()
	for _, src := range programs {
		shared, err := driver.Check(loadWith(t, src, nil))
		if err != nil {
			t.Fatal(err)
		}
		own, err := driver.Check(loadWith(t, src, func(o *driver.LoadOptions) { o.NoStdUnit = true }))
		if err != nil {
			t.Fatal(err)
		}
		if shared.Render() != own.Render() || shared.HasErrors() != own.HasErrors() {
			t.Fatalf("shared std unit differs from the module's own std:\n--- shared\n%s--- own\n%s", shared.Render(), own.Render())
		}
	}
	hits, builds := sem.StdUnitStats()
	if builds-builds0 > 1 || hits == 0 {
		t.Fatalf("std unit builds %d (want at most 1), hits %d", builds-builds0, hits)
	}
}

func TestStdFilesKeepTheirIDsWhateverTheUserFilesAre(t *testing.T) {
	a := loadWith(t, "fn main() {}\n", nil)
	b := loadWith(t, "fn helper() {}\nfn main() { helper() }\n", nil)
	if err := a.EnsureParsed(); err != nil {
		t.Fatal(err)
	}
	if err := b.EnsureParsed(); err != nil {
		t.Fatal(err)
	}
	for path, p := range a.Packages {
		if !p.Std {
			continue
		}
		for i, tree := range p.Files {
			other := b.Packages[path].Files[i]
			if tree.File.ID == 0 || tree.File.ID != other.File.ID || a.FileStore.File(tree.File.ID) == nil || b.FileStore.File(tree.File.ID).Name != tree.File.Name {
				t.Fatalf("%s: std file IDs differ between modules (%d, %d)", tree.File.Name, tree.File.ID, other.File.ID)
			}
		}
	}
}

// Every fixture of the sweep reports and lowers the same with the shared std unit as with the module's own std: diagnostics, MIR and its rendering.
func TestStdUnitMatchesOwnStdOnTheSweep(t *testing.T) {
	for _, corpus := range []string{"sem", "run"} {
		paths, err := fixture.Corpus("../../..", corpus)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range fixture.ShardPaths(paths) {
			fx, ok := readSweepFixture(t, path)
			if !ok {
				continue
			}
			t.Run(corpus+"/"+fx.name, func(t *testing.T) {
				t.Parallel()
				root := t.TempDir()
				writeSweep(t, root, fx.files)
				outcome := func(noUnit bool) string {
					m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: stdRoot(t), Test: fx.test, Entry: fx.entry, NoStdUnit: noUnit})
					if err != nil {
						return "load: " + err.Error()
					}
					a, err := driver.Analyze(m)
					if err != nil {
						return "fault: " + err.Error()
					}
					out := a.Res.Render()
					if a.Prog != nil {
						out += a.Prog.Dump() + a.Prog.Render()
					}
					return out
				}
				if shared, own := outcome(false), outcome(true); shared != own {
					t.Fatalf("shared std unit differs from the module's own std\n--- shared\n%.2000s\n--- own\n%.2000s", shared, own)
				}
			})
		}
	}
}

func TestStdFilesStayUnderTheReservation(t *testing.T) {
	m := loadWith(t, "fn main() {}\n", nil)
	if err := m.EnsureParsed(); err != nil {
		t.Fatal(err)
	}
	files := 0
	for _, p := range m.Packages {
		if p.Std {
			files += len(p.Files)
		}
	}
	if files == 0 || files >= 900 {
		t.Fatalf("std has %d files; raise stdReserve before it reaches 1024", files)
	}
}

// A std edit that only touches a comment still shows in the parsed source.
func TestSharedStdParseSeesAnEqualLengthCommentEdit(t *testing.T) {
	std := t.TempDir()
	write := func(comment string) {
		os.MkdirAll(filepath.Join(std, "prelude"), 0o755)
		os.WriteFile(filepath.Join(std, "prelude", "prelude.kg"), []byte("// "+comment+"\npub fn zero() -> Int {\n    0\n}\n"), 0o644)
	}
	srcOf := func() string {
		root := t.TempDir()
		os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"c\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
		os.WriteFile(filepath.Join(root, "main.kg"), []byte("fn main() {}\n"), 0o644)
		m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.EnsureParsed(); err != nil {
			t.Fatal(err)
		}
		return string(m.Packages["std/prelude"].Files[0].File.Src)
	}
	write("alpha comment")
	first := srcOf()
	write("omega comment")
	if second := srcOf(); second == first || !strings.Contains(second, "omega") {
		t.Fatalf("the second module read a stale std source:\n%s", second)
	}
}

// A test entity read from a lazy check is found again by declaration in an eager one, whose ids may differ.
func TestTestEntityIsFoundByDeclarationAcrossChecks(t *testing.T) {
	src := "fn main() {}\n\ntest \"first\" {\n    assert(1 + 1 == 2)\n}\n\ntest \"second\" {\n    assert(true)\n}\n"
	lazy, err := driver.Analyze(loadWith(t, src, func(o *driver.LoadOptions) { o.Test, o.LazyStd = true, true }))
	if err != nil {
		t.Fatal(err)
	}
	eager, err := driver.Analyze(loadWith(t, src, func(o *driver.LoadOptions) { o.Test = true }))
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for id := range lazy.Res.Entities {
		e := lazy.Res.Entity(sem.EntityID(id))
		if e.Kind != sem.EntTest || lazy.Res.Packages[e.Pkg].Std {
			continue
		}
		other := eager.Res.EntityOfDecl(lazy.Res.DeclID(sem.EntityID(id)))
		if other == 0 || eager.Res.Entity(other).Name != e.Name || eager.Res.Entity(other).Kind != sem.EntTest {
			t.Fatalf("test %q is not found by its declaration in the other check", e.Name)
		}
		found++
	}
	if found != 2 {
		t.Fatalf("found %d tests, want 2", found)
	}
}
