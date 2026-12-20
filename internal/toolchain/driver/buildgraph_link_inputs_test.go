package driver_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"kigumi/internal/toolchain/buildgraph"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

func TestBuildProgramGeneratedLinkInput(t *testing.T) {
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	for _, kind := range []string{"object", "library"} {
		t.Run(kind, func(t *testing.T) {
			root, out := t.TempDir(), t.TempDir()
			write := func(name, body string) {
				t.Helper()
				file := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("mod.kg", `Module { name: "generatedlink" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }`)
			write("cmd/app/main.kg", "extern(C) {\n    fn generated() -> Int\n    fn bonus() -> Int\n}\nlet value = unsafe { generated() + bonus() }\nprint \"${value}\"\n")
			write("native.c", "long long generated(void) { return 37; }\n")
			write("bonus.c", "long long bonus(void) { return EXTRA_VALUE; }\n")
			attach := "app.addObject(obj)"
			var descriptors []driver.FrameworkDescriptor
			if kind == "library" {
				ar, err := exec.LookPath("ar")
				if err != nil {
					t.Skip("no ar")
				}
				descriptors = []driver.FrameworkDescriptor{{Name: "test/ar", Tools: map[string]driver.ToolProgram{"ar": {Path: ar, Args: []string{"rcs"}}}}}
				attach = `let lib = b.runToolOutput(b.framework("test/ar", ""), "ar", Array.of("$out:0", "$in:0"), Array.of(obj), "generated.a", Array.empty[build.Secret]())?
    app.addLibrary(lib)`
			}
			write("build.kg", fmt.Sprintf(`import build from std/build
fn configure(b: build.Builder) -> Void! {
    let app = b.executable("app", "cmd/app", b.request().target())?
    let obj = b.runToolOutput(b.toolchain(), "cc", Array.of("-c", "$in:0", "-o", "$out:0"), Array.of(b.file("native.c")?), "generated.o", Array.empty[build.Secret]())?
    %s
    app.addSource(b.file("bonus.c")?)
    app.cflags(Array.of("-DEXTRA_VALUE=5"))
}
`, attach))
			std, _ := filepath.Abs("../../../std")
			p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
			if err != nil || !ok {
				t.Fatalf("load: %v %v", ok, err)
			}
			g, err := p.Run(buildconfig.HostTarget(), nil, out)
			if err != nil {
				t.Fatal(err)
			}
			rg, err := driver.ResolveGraph(testCompiler(), g, descriptors)
			if err != nil {
				t.Fatal(err)
			}
			wantOrder := []string{"t0", "a0"}
			if kind == "library" {
				wantOrder = []string{"t0", "t1", "a0"}
			}
			if !reflect.DeepEqual(rg.Order, wantOrder) {
				t.Fatalf("order: %v, want %v", rg.Order, wantOrder)
			}
			if plan := driver.PlanJSON(rg, nil); !strings.Contains(plan, `"linkFiles"`) || !strings.Contains(plan, "-DEXTRA_VALUE=5") {
				t.Fatalf("missing link input/compiler flags in plan: %s", plan)
			}
			var stderr bytes.Buffer
			if err := driver.ExecuteGraph(p, rg, out, driver.ExecOptions{ToolEnv: testToolEnv()}, &stderr); err != nil {
				t.Fatalf("execute: %v\n%s", err, &stderr)
			}
			got, err := exec.Command(filepath.Join(out, "app")).Output()
			if err != nil || string(got) != "42\n" {
				t.Fatalf("app: %q %v", got, err)
			}
		})
	}
}

func TestBuildLinkInputValidation(t *testing.T) {
	t.Parallel()
	g := &buildgraph.Graph{Artifacts: []*buildgraph.Artifact{{ID: 0, Name: "app", Kind: "executable", LinkFiles: []int{0}}}}
	if _, err := driver.ResolveGraph(testCompiler(), g, nil); err == nil || !strings.Contains(err.Error(), "input 0") {
		t.Fatalf("invalid input: %v", err)
	}
	g.Files = []buildgraph.FileRef{{ID: 0, Kind: "artifactOutput", Artifact: 0}}
	if _, err := driver.ResolveGraph(testCompiler(), g, nil); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("self dependency: %v", err)
	}
	g.Artifacts[0].Target.Triple = "x86_64-freestanding"
	if _, err := driver.ResolveGraph(testCompiler(), g, nil); err == nil || !strings.Contains(err.Error(), "hosted target") {
		t.Fatalf("archive link input: %v", err)
	}
}
