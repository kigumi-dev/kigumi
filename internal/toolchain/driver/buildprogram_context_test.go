package driver_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

func TestBuildProgramContextKeyRejected(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"ctxbp\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "build.kg"), []byte(strings.Join([]string{
		"import build from std/build",
		"import {stdout} from std/os",
		"",
		"fn configure(b: build.Builder) -> Void! {",
		"    _ = stdout.write(\"configuring\\n\".toBytes())?",
		"    let a = b.executable(\"app\", \"\", b.request().target())?",
		"}",
	}, "\n")+"\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte("print \"hi\"\n"), 0o644)
	std, _ := filepath.Abs("../../../std")
	_, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if !ok || err == nil {
		t.Fatalf("expected configure's stdout read to be rejected, got ok=%v err=%v", ok, err)
	}
	if !strings.Contains(err.Error(), "E2258") || !strings.Contains(err.Error(), "build program entry `configure` requires context key `stdout`") {
		t.Fatalf("expected E2258 naming configure and stdout:\n%v", err)
	}
}

func TestBuildProgramContextOpenedInsideIsAccepted(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"ctxbpok\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "build.kg"), []byte(strings.Join([]string{
		"import build from std/build",
		"import io from std/io",
		"import stdio from std/os",
		"import {stdout} from std/os",
		"",
		"fn configure(b: build.Builder) -> Void! {",
		"    let streams = stdio.Stdio { stdin: io.BytesReader.new(\"\".toBytes()), stdout: io.BytesWriter.new(), stderr: io.BytesWriter.new() }",
		"    context (streams) {",
		"        _ = stdout.write(\"configuring\\n\".toBytes())?",
		"    }",
		"    let a = b.executable(\"app\", \"\", b.request().target())?",
		"}",
	}, "\n")+"\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte("print \"hi\"\n"), 0o644)
	std, _ := filepath.Abs("../../../std")
	_, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if !ok || err != nil {
		t.Fatalf("a build program that opens its own context must load, got ok=%v err=%v", ok, err)
	}
}

func TestBuildProgramPrintOnlyInBuildPackage(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	lib := filepath.Join(root, "lib")
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(lib, "mod.kg"), []byte("Module {\n    name: \"lib\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(lib, "lib.kg"), []byte("pub fn value() -> Int {\n    3\n}\n"), 0o644)
	os.WriteFile(filepath.Join(app, "mod.kg"), []byte("Module {\n    name: \"app\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nRequire { name: \"lib\", version: \"v1.0.0\", url: \"https://example.invalid/lib.git\" }\n"), 0o644)
	os.WriteFile(filepath.Join(app, "mod.local.kg"), []byte("Replace { name: \"lib\", path: \"../lib\" }\n"), 0o644)
	os.WriteFile(filepath.Join(app, "main.kg"), []byte("print(\"hi\")\n"), 0o644)
	os.WriteFile(filepath.Join(app, driver.BuildFileName), []byte(`import build from std/build
import lib from lib

fn note(s: String) {
    print(s)
    eprint("err:${s}")
}

fn configure(b: build.Builder) -> Void! {
    note("build ${lib.value()}")
}
`), 0o644)
	std, _ := filepath.Abs("../../../std")
	p, ok, err := driver.LoadBuildProgram(app, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil || !ok {
		t.Fatalf("load: ok=%v err=%v", ok, err)
	}
	var out, errOut bytes.Buffer
	if _, err := p.Run(buildconfig.HostTarget(), nil, t.TempDir(), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if out.String() != "build 3\n" || errOut.String() != "err:build 3\n" {
		t.Fatalf("stdout=%q stderr=%q", out.String(), errOut.String())
	}

	os.WriteFile(filepath.Join(lib, "lib.kg"), []byte("pub fn value() -> Int {\n    3\n}\n\npub fn leak() {\n    print(\"dependency\")\n}\n"), 0o644)
	if _, ok, err := driver.LoadBuildProgram(app, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std}); !ok || err == nil || !strings.Contains(err.Error(), "E100") || !strings.Contains(err.Error(), "undefined name `print`") {
		t.Fatalf("dependency library print should be rejected, got ok=%v err=%v", ok, err)
	}
}
