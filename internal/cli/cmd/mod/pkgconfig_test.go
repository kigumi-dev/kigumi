package mod_test

import (
	"encoding/json"
	"fmt"
	"kigumi/internal/devkit/hosttool"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/toolchain/artifact"
	"kigumi/internal/toolchain/native/pkgconfig"
)

func TestPkgConfigCommandProtectsOutput(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "keep.json")
	if err := os.WriteFile(path, []byte("user data\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := clitest.Execute(t, "mod", "-C", root, "pkg-config", "--output", "keep.json", "missing")
	if code == 0 || !strings.Contains(stderr, "refusing to replace") {
		t.Fatalf("%d %s", code, stderr)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "user data\n" {
		t.Fatal("overwrote unrelated file")
	}
	code, _, _ = clitest.Execute(t, "mod", "-C", root, "pkg-config", "missing")
	if code == 0 {
		t.Fatal("accepted missing output")
	}
}

func TestBuildReleaseRecordedPkgConfig(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux native inputs")
	}
	if _, err := exec.LookPath("pkg-config"); err != nil {
		t.Skip("pkg-config unavailable")
	}
	zig, ok := hosttool.ManagedZig(zigHome())
	if !ok {
		t.Skip("zig unavailable")
	}
	root := t.TempDir()
	sdk := filepath.Join(root, "sdk path")
	pcdir := filepath.Join(root, "pc files")
	write := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(sdk, "include", "value.h"), "#define SDK_VALUE 3\n")
	write(filepath.Join(sdk, "lib", "value.c"), "int library_value(void) { return 4; }\n")
	for _, args := range [][]string{{"cc", "-c", filepath.Join(sdk, "lib", "value.c"), "-o", filepath.Join(sdk, "lib", "value.o")}, {"ar", "rcs", filepath.Join(sdk, "lib", "libsample.a"), filepath.Join(sdk, "lib", "value.o")}} {
		if out, err := exec.Command(zig, args...).CombinedOutput(); err != nil {
			t.Fatalf("zig %v: %v %s", args, err, out)
		}
	}
	write(filepath.Join(root, "native.c"), "#include <value.h>\nint library_value(void);\nint selected(void) { return SDK_VALUE + FEATURE + library_value() + sizeof(TEXT) - 1; }\n")
	write(filepath.Join(root, "wrapper.h"), "#include <value.h>\n#define WRAPPER_VALUE SDK_VALUE\n")
	write(filepath.Join(root, "main.kg"), "import c from c/sdk\nextern(C) { fn selected() -> i32 }\nlet value = unsafe { selected() }\nprint \"${value}:${c.WRAPPER_VALUE}\"\n")
	write(filepath.Join(root, "unused", "unused.kg"), "pub fn value() -> Int { 1 }\n")
	write(filepath.Join(root, "mod.kg"), `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { c: "native.c", package: ".", when: "linux" }
Native { config: "native/sdk.json", package: ".", when: "linux" }
Native { config: "absent.json", package: "unused" }
Native { config: "absent.json", when: "darwin" }
Header { path: "wrapper.h", package: "sdk", config: "native/sdk.json", when: "linux" }
`)
	writePC := func(feature int) {
		escaped := strings.ReplaceAll(filepath.ToSlash(sdk), " ", `\ `)
		write(filepath.Join(pcdir, "sample.pc"), fmt.Sprintf("Name: sample\nDescription: recorded release test\nVersion: 1.0\nCflags: -I%s/include -DFEATURE=%d -DTEXT='\"hello world\"'\nLibs: -L%s/lib -lsample\n", escaped, feature, escaped))
	}
	writePC(5)
	t.Setenv("PKG_CONFIG_LIBDIR", pcdir)
	t.Setenv("PKG_CONFIG_PATH", "")
	t.Setenv("KIGUMI_CFLAGS", "")
	discover := func() {
		t.Helper()
		code, _, stderr := clitest.Execute(t, "mod", "-C", root, "pkg-config", "--output", "native/sdk.json", "sample")
		if code != 0 {
			t.Fatalf("discovery %d: %s", code, stderr)
		}
	}
	write(filepath.Join(root, "native", "sdk.json"), `{"schemaVersion":2}`)
	code, _, stderr := clitest.Execute(t, "mod", "-C", root, "pkg-config", "--output", "native/sdk.json", "sample")
	if code == 0 || !strings.Contains(stderr, "unsupported native config schemaVersion") {
		t.Fatalf("future config overwrite %d: %s", code, stderr)
	}
	code, _, stderr = clitest.Execute(t, "mod", "-C", root, "pkg-config", "--replace", "--output", "native/sdk.json", "sample")
	if code != 0 {
		t.Fatalf("explicit config replacement %d: %s", code, stderr)
	}
	discover()
	configPath := filepath.Join(root, "native", "sdk.json")
	record, err := pkgconfig.Read(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if record.Environment["PKG_CONFIG_LIBDIR"] != pcdir {
		t.Fatalf("%+v", record)
	}
	std, _ := filepath.Abs("../../../../std")
	output := filepath.Join(t.TempDir(), "app")
	build := func(want string) artifact.Fingerprint {
		t.Helper()
		code, _, stderr := clitest.Execute(t, "--std", std, "build", "--release", "-o", output, root)
		if code != 0 || strings.Contains(stderr, "release-ambient-cflags") {
			t.Fatalf("build %d: %s", code, stderr)
		}
		got, err := exec.Command(output).CombinedOutput()
		if err != nil || string(got) != want {
			t.Fatalf("runtime %q: %v", got, err)
		}
		fingerprint, exists, err := artifact.ReadFingerprintSidecar(output)
		if err != nil || !exists || fingerprint.NativeDigest == "" {
			t.Fatalf("fingerprint %+v %v %v", fingerprint, exists, err)
		}
		return fingerprint
	}
	t.Setenv("PKG_CONFIG_LIBDIR", filepath.Join(root, "absent"))
	before := build("23:3\n")
	writePC(6)
	code, _, stderr = clitest.Execute(t, "--std", std, "build", "--release", "-o", output, root)
	if code == 0 || !strings.Contains(stderr, "changed or is missing") {
		t.Fatalf("stale metadata %d: %s", code, stderr)
	}
	t.Setenv("PKG_CONFIG_LIBDIR", pcdir)
	discover()
	t.Setenv("PKG_CONFIG_LIBDIR", filepath.Join(root, "absent"))
	after := build("24:3\n")
	if before.NativeDigest == after.NativeDigest {
		t.Fatal("changed pkg-config flags did not change fingerprint")
	}
	record, _ = pkgconfig.Read(configPath)
	for i, arg := range record.CFlags {
		if arg == "-DFEATURE=6" {
			record.CFlags[i] = "-DFEATURE=7"
		}
	}
	data, _ := json.Marshal(record)
	write(configPath, string(data))
	edited := build("25:3\n")
	if edited.NativeDigest == after.NativeDigest {
		t.Fatal("recorded flag edit did not change fingerprint")
	}
	originalLD := append([]string{}, record.LDFlags...)
	record.LDFlags = append(record.LDFlags, "-lchino_missing_recorded_library")
	data, _ = json.Marshal(record)
	write(configPath, string(data))
	code, _, stderr = clitest.Execute(t, "--std", std, "build", "--release", "-o", output, root)
	if code == 0 || !strings.Contains(stderr, "release-native-link-identity") {
		t.Fatalf("unresolved recorded library %d: %s", code, stderr)
	}
	record.LDFlags = originalLD
	data, _ = json.Marshal(record)
	write(configPath, string(data))
	t.Setenv("KIGUMI_CFLAGS", "-DUNDECLARED=1")
	code, _, stderr = clitest.Execute(t, "--std", std, "build", "--release", "-o", output, root)
	if code == 0 || !strings.Contains(stderr, "release-ambient-cflags") {
		t.Fatalf("ambient flags accepted %d: %s", code, stderr)
	}
}

func TestBuildReleaseRecordedSharedLibrary(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux shared-library runtime")
	}
	if _, err := exec.LookPath("pkg-config"); err != nil {
		t.Skip("pkg-config unavailable")
	}
	zig, ok := hosttool.ManagedZig(zigHome())
	if !ok {
		t.Skip("zig unavailable")
	}
	root := t.TempDir()
	sdk := filepath.Join(root, "shared sdk")
	write := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(sdk, "include", "placeholder.h"), "")
	header := filepath.Join(t.TempDir(), "value.h")
	write(header, "#define SDK_VALUE 3\n")
	if err := os.Symlink(header, filepath.Join(sdk, "include", "value.h")); err != nil {
		t.Fatal(err)
	}
	buildLibrary := func(value int) {
		t.Helper()
		source, output := filepath.Join(sdk, "lib", "value.c"), filepath.Join(sdk, "lib", "librecorded.so")
		write(source, fmt.Sprintf("int library_value(void) { return %d; }\n", value))
		if out, err := exec.Command(zig, "cc", "-shared", "-fPIC", "-Wl,-soname,librecorded.so", source, "-o", output).CombinedOutput(); err != nil {
			t.Fatalf("shared library: %v %s", err, out)
		}
	}
	buildLibrary(8)
	escaped := strings.ReplaceAll(filepath.ToSlash(sdk), " ", `\ `)
	pcdir := filepath.Join(root, "pc")
	write(filepath.Join(pcdir, "recorded.pc"), fmt.Sprintf("Name: recorded\nDescription: shared runtime test\nVersion: 1.0\nCflags: -I%s/include\nLibs: -L%s/lib -lrecorded -Wl,-rpath,%s/lib\n", escaped, escaped, escaped))
	write(filepath.Join(root, "wrapper.h"), "#include <value.h>\n")
	write(filepath.Join(root, "main.kg"), "import c from c/sdk\nextern(C) { fn library_value() -> i32 }\nlet value = unsafe { library_value() }\nprint \"${value}:${c.SDK_VALUE}\"\n")
	write(filepath.Join(root, "mod.kg"), `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Native { config: "native/sdk.json", package: ".", when: "linux" }
Header { path: "wrapper.h", package: "sdk", config: "native/sdk.json", when: "linux" }
`)
	t.Setenv("PKG_CONFIG_LIBDIR", pcdir)
	t.Setenv("PKG_CONFIG_PATH", "")
	t.Setenv("KIGUMI_CFLAGS", "")
	t.Setenv("LD_LIBRARY_PATH", "")
	if code, _, stderr := clitest.Execute(t, "mod", "-C", root, "pkg-config", "--output", "native/sdk.json", "recorded"); code != 0 {
		t.Fatalf("discovery %d: %s", code, stderr)
	}
	t.Setenv("PKG_CONFIG_LIBDIR", filepath.Join(root, "not-present"))
	std, _ := filepath.Abs("../../../../std")
	output := filepath.Join(t.TempDir(), "app")
	build := func(want string) artifact.Fingerprint {
		t.Helper()
		if code, _, stderr := clitest.Execute(t, "--std", std, "build", "--release", "-o", output, root); code != 0 {
			t.Fatalf("release %d: %s", code, stderr)
		}
		got, err := exec.Command(output).CombinedOutput()
		if err != nil || string(got) != want {
			t.Fatalf("runtime %q: %v", got, err)
		}
		fp, ok, err := artifact.ReadFingerprintSidecar(output)
		if err != nil || !ok {
			t.Fatalf("fingerprint %v %v", ok, err)
		}
		return fp
	}
	before := build("8:3\n")
	buildLibrary(9)
	after := build("9:3\n")
	if before.NativeDigest == "" || before.NativeDigest == after.NativeDigest {
		t.Fatal("shared library update did not change fingerprint")
	}
}
