package driver_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"kigumi/internal/toolchain/artifact"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/policy"
)

func sourceCompiler(t *testing.T, name string) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("uses the Linux system runtime")
	}
	compiler, err := testCompiler().LookTool(name)
	if err != nil || testCompiler().CCompiler() == nil {
		t.Skip("system compiler and Kigumi C compiler required")
	}
	return compiler
}

func buildSourceModule(t *testing.T, root, want string, flags ...string) *driver.Module {
	t.Helper()
	m := nativeScopeLoad(t, root, driver.LoadOptions{Policy: policy.Release()})
	if report := policy.Evaluate(m.Violations, policy.Release(), driver.LinkIdentityViolations(m, buildconfig.HostTarget())...); report.HasErrors() {
		t.Fatal(report.Render())
	}
	output := filepath.Join(t.TempDir(), "app")
	var stderr bytes.Buffer
	var report driver.BuildReport
	if ok, err := driver.BuildWith(m, output, &stderr, driver.BuildOptions{Report: &report, CFlags: flags}); err != nil || !ok {
		t.Fatalf("build: %v %v\n%s", ok, err, stderr.String())
	}
	command := exec.Command(output)
	command.Env = slices.DeleteFunc(os.Environ(), func(value string) bool { return strings.HasPrefix(value, "LD_LIBRARY_PATH=") })
	got, err := command.CombinedOutput()
	if err != nil || string(got) != want {
		t.Fatalf("run: %q %v, want %q", got, err, want)
	}
	fp, ok, err := artifact.ReadFingerprintSidecar(output)
	if err != nil || !ok || fp.NativeDigest == "" || len(report.NativeInputs) == 0 {
		t.Fatalf("native identity: %+v %v %v", fp, ok, err)
	}
	return m
}

func TestSystemCXXSourceBuildAndIdentity(t *testing.T) {
	compiler := sourceCompiler(t, "g++")
	root := t.TempDir()
	wrapper := filepath.Join(root, "compiler")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nexec "+fmt.Sprintf("%q", compiler)+" \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	nativeScopeFile(t, root, "mod.kg", fmt.Sprintf(`Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { cxx: "a/native", package: "a", compiler: %q, cxx_std: "c++17", cxx_runtime: "libstdc++" }
Source { c: "a/plain.c", package: "a" }
Source { cxx: "absent", package: "b", compiler: "missing-compiler", cxx_runtime: "libstdc++" }
Source { objc: "absent", when: "darwin", compiler: "missing-compiler" }
Native { package: "a", include: ["include"], define: ["DEFINED_VALUE=4"] }
`, wrapper))
	nativeScopeFile(t, root, "main.kg", "import a from app/a\nprint \"${a.value()}\"\n")
	nativeScopeFile(t, root, "a/a.kg", "extern(C) { fn native_value() -> i64 }\npub fn value() -> Int { unsafe { native_value() } }\n")
	nativeScopeFile(t, root, "b/b.kg", "pub fn value() -> Int { 0 }\n")
	nativeScopeFile(t, root, "include/value.h", "#define HEADER_VALUE 5\n")
	nativeScopeFile(t, root, "include/optimized.h", "#define OPTIMIZED_VALUE 0\n")
	nativeScopeFile(t, root, "artifact-include/artifact.h", "#define ARTIFACT_HEADER 7\n")
	nativeScopeFile(t, root, "a/plain.c", "long long c_value(void) { return 7; }\n")
	nativeScopeFile(t, root, "a/native/a.cc", "extern \"C\" long long cc_value() { return 2; }\n")
	nativeScopeFile(t, root, "a/native/a.cxx", "extern \"C\" long long cxx_value() { return 3; }\n")
	nativeScopeFile(t, root, "a/native/a.cpp", `#include <string>
#include "value.h"
#include "artifact.h"
static_assert(ARTIFACT_VALUE == ARTIFACT_HEADER);
#ifdef __OPTIMIZE__
#include "optimized.h"
#endif
static_assert(__cplusplus >= 201703L);
extern "C" long long c_value();
extern "C" long long cc_value();
extern "C" long long cxx_value();
extern "C" long long native_value() {
    try { throw std::string("abc"); }
    catch (const std::string& value) { return value.size() + HEADER_VALUE + DEFINED_VALUE + c_value() + cc_value() + cxx_value(); }
}
`)
	nativeScopeFile(t, root, "a/native/wrong_windows.cpp", "#error wrong target\n")
	nativeScopeFile(t, root, "a/native/skipped.m", "#error wrong kind\n")
	flags := []string{"-I" + filepath.Join(root, "artifact-include"), "-DARTIFACT_VALUE=7"}
	nativeScopeFile(t, root, "build.kg", fmt.Sprintf(`import build from std/build
fn configure(b: build.Builder) -> Void! {
 let app = b.executable("app", ".", b.request().target())?
 app.cflags(Array.of(%q, %q))
}
`, flags[0], flags[1]))
	m := buildSourceModule(t, root, "24\n", flags...)
	if len(m.Sources) != 4 || len(m.SourceWarnings) != 1 {
		t.Fatalf("source selection: %v %+v", m.Sources, m.SourceWarnings)
	}
	encoded, _ := json.Marshal(m.NativeInputs)
	for _, part := range []string{"cc1plus", "libstdc++", "libgcc_s", "value.h", "optimized.h", "artifact.h", "basic_string.h", `"cxx_std":"c++17"`, `"runtimeSearch"`} {
		if !strings.Contains(string(encoded), part) {
			t.Errorf("native identity lacks %s", part)
		}
	}
	before := string(encoded)
	encoded, _ = json.Marshal(sourcePlanInputs(t, root))
	if string(encoded) != before {
		t.Fatal("unchanged inputs changed native identity")
	}
	nativeScopeFile(t, root, "include/value.h", "#define HEADER_VALUE 6\n")
	encoded, _ = json.Marshal(sourcePlanInputs(t, root))
	if string(encoded) == before {
		t.Fatal("included header did not change native identity")
	}
	before = string(encoded)
	file, err := os.OpenFile(wrapper, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("\n"); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	encoded, _ = json.Marshal(sourcePlanInputs(t, root))
	if string(encoded) == before {
		t.Fatal("compiler content did not change native identity")
	}
}

func TestObjectiveCSourceBuild(t *testing.T) {
	compiler := sourceCompiler(t, "clang++")
	root := t.TempDir()
	nativeScopeFile(t, root, "mod.kg", fmt.Sprintf(`Module { name: "objcapp" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { objc: "objc", compiler: %q }
Source { objcxx: "objcxx", compiler: %q, cxx_std: "c++20", cxx_runtime: "libstdc++" }
Native { cflags: ["-fblocks"] }
`, compiler, compiler))
	nativeScopeFile(t, root, "main.kg", "extern(C) { fn native_value() -> i64 }\nlet value = unsafe { native_value() }\nprint \"${value}\"\n")
	nativeScopeFile(t, root, "objc/value.m", `#if !defined(__OBJC__) || !defined(__BLOCKS__)
#error Objective-C blocks required
#endif
typedef int (^Operation)(int);
long long objc_value(void) { return 7; }
`)
	nativeScopeFile(t, root, "objcxx/value.mm", `#include <string>
#if !defined(__OBJC__) || !defined(__BLOCKS__)
#error Objective-C++ blocks required
#endif
static_assert(__cplusplus >= 202002L);
extern "C" long long objc_value(void);
extern "C" long long native_value() { return objc_value() + std::string("abc").size(); }
`)
	m := buildSourceModule(t, root, "10\n")
	encoded, _ := json.Marshal(m.NativeInputs)
	if !strings.Contains(string(encoded), "libobjc") {
		t.Fatal("Objective-C runtime missing from native identity")
	}
}

func TestSourceLanguageRejectsCrossTarget(t *testing.T) {
	root := t.TempDir()
	nativeScopeFile(t, root, "mod.kg", `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { cxx: "value.cpp", compiler: "not-consulted", cxx_runtime: "libstdc++" }`)
	nativeScopeFile(t, root, "main.kg", "print \"1\"\n")
	nativeScopeFile(t, root, "value.cpp", "")
	target, _ := buildconfig.TargetFromTriple("aarch64-linux-gnu", "")
	_, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), Target: target})
	if err == nil || !strings.Contains(err.Error(), "hosted default target") {
		t.Fatalf("cross source: %v", err)
	}
}

func TestSourceLanguageRejectsIncompatibleRuntime(t *testing.T) {
	compiler := sourceCompiler(t, "g++")
	root := t.TempDir()
	nativeScopeFile(t, root, "mod.kg", fmt.Sprintf(`Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { cxx: "value.cpp", compiler: %q, cxx_runtime: "libc++" }`, compiler))
	nativeScopeFile(t, root, "main.kg", "print \"ready\"\n")
	nativeScopeFile(t, root, "value.cpp", "")
	err := sourceBuildError(t, root)
	if err == nil || !strings.Contains(err.Error(), "select clang++") {
		t.Fatalf("incompatible runtime: %v", err)
	}
}

func TestSourceLanguageMissingObjectiveCRuntime(t *testing.T) {
	compiler := sourceCompiler(t, "clang++")
	root := t.TempDir()
	wrapper := filepath.Join(root, "compiler")
	script := "#!/bin/sh\ncase \"$*\" in *-print-file-name=libobjc.so) echo libobjc.so ;; *) exec " + fmt.Sprintf("%q", compiler) + " \"$@\" ;; esac\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	nativeScopeFile(t, root, "mod.kg", fmt.Sprintf(`Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { objc: "value.m", compiler: %q }`, wrapper))
	nativeScopeFile(t, root, "main.kg", "print \"ready\"\n")
	nativeScopeFile(t, root, "value.m", "")
	err := sourceBuildError(t, root)
	if err == nil || !strings.Contains(err.Error(), `cannot resolve runtime "libobjc.so"`) {
		t.Fatalf("missing Objective-C runtime: %v", err)
	}
}

func TestSourceLanguageDuplicateDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name, records string
		conflict      bool
	}{
		{"legacy", `Source { c: "value.c" }
Source { asm: "value.c" }`, false},
		{"language", `Source { c: "value.c" }
Source { cxx: "value.c", compiler: "not-consulted", cxx_runtime: "libstdc++" }`, true},
		{"standard", `Source { cxx: "value.c", compiler: "not-consulted", cxx_std: "c++17", cxx_runtime: "libstdc++" }
Source { cxx: "value.c", compiler: "not-consulted", cxx_std: "c++20", cxx_runtime: "libstdc++" }`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			nativeScopeFile(t, root, "mod.kg", "Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"+tc.records)
			nativeScopeFile(t, root, "main.kg", "")
			nativeScopeFile(t, root, "value.c", "")
			m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()})
			if tc.conflict {
				if err == nil || !strings.Contains(err.Error(), "conflicting language or compiler") {
					t.Fatalf("conflicting Source: %v", err)
				}
			} else if err != nil || len(m.Sources) != 1 {
				t.Fatalf("legacy duplicate Source: %v", err)
			}
		})
	}
}
