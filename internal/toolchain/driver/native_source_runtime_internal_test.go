package driver

import (
	"bytes"
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
)

func TestSystemSourceTransitiveRuntimeSearch(t *testing.T) {
	compiler := internalTestCompiler()
	cc := compiler.CCompiler()
	if runtime.GOOS != "linux" || !link.IsZig(cc) {
		t.Skip("requires Linux Zig linker")
	}
	root := t.TempDir()
	write := func(name, source string) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	library := func(name, source string, dependencies ...string) string {
		t.Helper()
		path := write(name+".c", source)
		output := filepath.Join(root, name)
		args := append(slices.Clone(cc[1:]), "-fPIC", "-shared", "-Wl,-soname,"+filepath.Base(name), "-o", output, path)
		args = append(args, dependencies...)
		if out, err := exec.Command(cc[0], args...).CombinedOutput(); err != nil {
			t.Fatalf("build runtime: %v\n%s", err, out)
		}
		return output
	}
	dependency := library("unwind/libgcc_s_probe.so", "int runtime_dependency(void) { return 42; }")
	primary := library("cxx runtime/libstdc++_probe.so", "int runtime_dependency(void); int runtime_entry(void) { return runtime_dependency(); }", dependency)
	source := write("main.c", "int runtime_entry(void); int main(void) { return runtime_entry() != 42; }")
	tool := &link.SourceToolchain{
		RuntimeInputs: []link.SourceIdentity{{Path: primary}, {Path: dependency}},
		RuntimeSearch: []string{filepath.Dir(primary), filepath.Dir(dependency)},
	}
	m := &Module{NativeInputs: []NativeInput{{Toolchain: tool}}}
	output := filepath.Join(root, "app")
	var stderr bytes.Buffer
	h := hostLink{
		m: m, compiler: compiler, cc: cc, args: append(slices.Clone(cc[1:]), "-Wl,--as-needed"),
		inputs: []string{source}, dir: root, t: buildconfig.HostTarget(), stderr: &stderr,
		lflags: []string{"-Xlinker", "-rpath", "-Xlinker", "$ORIGIN/preferred"},
	}
	if err := h.run(output); err != nil {
		t.Fatalf("%v\n%s", err, &stderr)
	}
	binary, err := elf.Open(output)
	if err != nil {
		t.Fatal(err)
	}
	defer binary.Close()
	needed, err := binary.ImportedLibraries()
	if err != nil || !slices.Contains(needed, filepath.Base(dependency)) {
		t.Fatalf("transitive runtime must be directly searchable: %v %v", needed, err)
	}
	search, err := binary.DynString(elf.DT_RUNPATH)
	if err != nil || len(search) != 1 || !strings.HasPrefix(search[0], "$ORIGIN/preferred:") {
		t.Fatalf("explicit runtime search must retain priority: %v %v", search, err)
	}
	command := exec.Command(output)
	command.Env = []string{}
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("run without library environment: %v\n%s", err, out)
	}
}
