package sem_test

import (
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

type streamFile struct {
	path string
	src  string
	test bool
}

func checkStreamModule(t *testing.T, buildProgram string, entries map[string]bool, files ...streamFile) *sem.Result {
	t.Helper()
	pkgs := map[string]*sem.Package{}
	for _, p := range semfixture.LoadStd(t, "../../../std") {
		pkgs[p.Path] = p
	}
	testFiles := map[*syntax.Tree]bool{}
	for _, f := range files {
		dir := filepath.ToSlash(filepath.Dir(f.path))
		p := pkgs[dir]
		if p == nil {
			p = &sem.Package{Path: dir}
			pkgs[dir] = p
		}
		tree := syntax.Parse(token.NewFile(f.path, []byte(f.src)))
		if tree.HasErrors() {
			t.Fatalf("%s has parse errors:\n%s", f.path, tree.Dump())
		}
		p.Files = append(p.Files, tree)
		if entries[f.path] {
			p.Entry = tree
		}
		if f.test {
			testFiles[tree] = true
		}
	}
	mod := &sem.Module{BuildProgram: buildProgram, TestFiles: testFiles}
	for _, p := range pkgs {
		mod.Packages = append(mod.Packages, p)
	}
	return sem.CheckWith(mod, schema.GenerateDerive)
}

func TestTestScopeAllowsTestHelperAndBlockOutput(t *testing.T) {
	res := checkStreamModule(t, "", nil,
		streamFile{path: "app/lib.kg", src: `import test from std/test

pub fn ordinary() {
    print("library")
}

test "ordinary block" {
    print("block-out")
    eprint("block-err")
}
`},
		streamFile{path: "app/lib_test.kg", test: true, src: `import test from std/test

fn testHelper(s: String) {
    print(s)
    eprint(s)
}

test "test file block" {
    testHelper("ok")
}
`},
	)
	out := res.Render()
	if strings.Count(out, "error[") != 1 || !strings.Contains(out, "E100") || !strings.Contains(out, "`print` is available in the entry file, test blocks and `_test.kg` helpers, and build.kg") {
		t.Fatalf("want only the ordinary helper's E100 note:\n%s", out)
	}
}

func TestTestScopeStillRejectsHostPureAndCollisions(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{"host in test file helper", `fn f() -> Void {
    _ = host
}
`, "E100"},
		{"host in test block", `import test from std/test

test "block" {
    _ = host
}
`, "E100"},
		{"pure helper print", `pure fn f() -> Void {
    print("x")
}
`, "E903"},
		{"test file declaration", `fn print(s: String) -> Void {
    _ = s
}
`, "E260"},
		{"import collision in test file", `import print from std/math
`, "E260"},
		{"test file top-level statement", `print("top")
`, "E915"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := checkStreamModule(t, "", nil, streamFile{path: "app/lib_test.kg", test: true, src: tc.src})
			if out := res.Render(); !strings.Contains(out, tc.want) {
				t.Fatalf("missing %s:\n%s", tc.want, out)
			}
		})
	}
	res := checkStreamModule(t, "", nil, streamFile{path: "app/lib.kg", src: `import test from std/test

fn print(s: String) -> Void {
    _ = s
}

test "block" {
    print("x")
}
`})
	if out := res.Render(); !strings.Contains(out, "E260") {
		t.Fatalf("a package with a test block must reject a print declaration:\n%s", out)
	}
}

func TestBuildProgramOutputStreamScope(t *testing.T) {
	res := checkStreamModule(t, "build", nil,
		streamFile{path: "build/build.kg", src: `import build from std/build

fn note(s: String) {
    print(s)
    eprint(s)
}

fn configure(b: build.Builder) -> Void! {
    note("configure")
}
`},
		streamFile{path: "dep/lib/lib.kg", src: `pub fn leak() {
    print("dependency")
}
`},
	)
	out := res.Render()
	if strings.Count(out, "error[") != 1 || !strings.Contains(out, "E100") || !strings.Contains(out, "dep/lib/lib.kg") {
		t.Fatalf("want only the dependency library's E100:\n%s", out)
	}
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{"host in configure", `import build from std/build

fn configure(b: build.Builder) -> Void! {
    _ = host
}
`, "E100"},
		{"pure helper print", `import build from std/build

pure fn note() -> Void {
    print("x")
}

fn configure(b: build.Builder) -> Void! {
    note()
}
`, "E903"},
		{"print declaration", `import build from std/build

fn print(s: String) -> Void {
    _ = s
}

fn configure(b: build.Builder) -> Void! {
}
`, "E260"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := checkStreamModule(t, "build", nil, streamFile{path: "build/build.kg", src: tc.src})
			if out := res.Render(); !strings.Contains(out, tc.want) {
				t.Fatalf("missing %s:\n%s", tc.want, out)
			}
		})
	}
}
