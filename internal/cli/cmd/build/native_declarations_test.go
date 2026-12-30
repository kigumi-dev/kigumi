package build_test

import (
	"fmt"
	"kigumi/internal/devkit/hosttool"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/toolchain/artifact"
)

func TestBuildReleaseNativeDeclarations(t *testing.T) {
	zig, ok := hosttool.ManagedZig(zigHome())
	if !ok {
		t.Skip("zig unavailable")
	}
	t.Setenv("KIGUMI_CFLAGS", "")
	root, sdk := t.TempDir(), t.TempDir()
	write := func(path, source string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "lib", "value.c"), "int library_value(void) { return 3; }\n")
	object, library := filepath.Join(root, "lib", "value.o"), filepath.Join(root, "lib", "libsample.a")
	for _, args := range [][]string{{"cc", "-c", filepath.Join(root, "lib", "value.c"), "-o", object}, {"ar", "rcs", library, object}} {
		if out, err := exec.Command(zig, args...).CombinedOutput(); err != nil {
			t.Fatalf("zig %v: %s %v", args, out, err)
		}
	}
	write(filepath.Join(sdk, "value.h"), "#define SDK_VALUE 4\n")
	write(filepath.Join(root, "native.c"), "#include <value.h>\n#if FEATURE != 7\n#error missing feature\n#endif\nint library_value(void);\nint selected(void) { return SDK_VALUE + library_value(); }\n")
	write(filepath.Join(root, "main.kg"), "extern(C) { fn selected() -> i32 }\nlet value = unsafe { selected() }\nprint \"${value}\"\n")
	write(filepath.Join(root, "mod.kg"), fmt.Sprintf(`Module { name: "app" }
Toolchain {
    kigumi: Kigumi { version: ">=0.1" }
    zig: Zig { version: "0.17.0" }
}
Source { c: "native.c", package: ".", when: "linux" }
Native { package: ".", when: "linux", include: [%q], define: ["FEATURE=7"], ldflags: ["-Wl,--export-dynamic"] }
Link { library: "sample", search: "lib", package: ".", when: "linux" }
`, filepath.ToSlash(sdk)))
	std, _ := filepath.Abs("../../../../std")
	out := filepath.Join(t.TempDir(), "app")
	args := []string{"--std", std, "build", "--release", "-o", out, root}
	code, _, stderr := clitest.Execute(t, args...)
	if code != 0 || strings.Contains(stderr, "release-ambient-cflags") {
		t.Fatalf("release build exit %d: %s", code, stderr)
	}
	if result, err := exec.Command(out).CombinedOutput(); err != nil || string(result) != "7\n" {
		t.Fatalf("runtime %q: %v", result, err)
	}
	fingerprint, exists, err := artifact.ReadFingerprintSidecar(out)
	if err != nil || !exists || fingerprint.NativeDigest == "" {
		t.Fatalf("native identity: %+v %v %v", fingerprint, exists, err)
	}
	t.Setenv("KIGUMI_CFLAGS", "-DUNDECLARED=1")
	if code, _, stderr := clitest.Execute(t, args...); code == 0 || !strings.Contains(stderr, "release-ambient-cflags") {
		t.Fatalf("ambient release exit %d: %s", code, stderr)
	}
}
