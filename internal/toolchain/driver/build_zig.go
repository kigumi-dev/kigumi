package driver

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"kigumi/internal/backend/llgen"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/native/link"
	"kigumi/internal/toolchain/native/rtcache"
	"kigumi/internal/toolchain/zig/store"
)

// zigRuntime is the compiled Zig translation unit of the runtime: its object
// path and the zig that produced it (for the artifact fingerprint).
type zigRuntime struct {
	object, compiler string
}

// zigCompilerFor picks the zig that compiles the runtime's Zig module: the C
// compiler when it is zig itself, else the module's pinned/on-PATH zig. A
// clang-only toolchain has no way to compile Zig source, so it is an error
// rather than a silent fallback to a second C implementation.
func zigCompilerFor(m *Module, cc []string) (string, error) {
	if link.IsZig(cc) {
		return cc[0], nil
	}
	path, err := m.ResolveZig()
	if err != nil {
		return "", err
	}
	if path != "" {
		return path, nil
	}
	if path, err := m.compiler.LookTool("zig"); err == nil {
		return path, nil
	}
	if path := m.installedZig(); path != "" {
		return path, nil
	}
	return "", fmt.Errorf("the runtime's float module is Zig source and needs a zig compiler; install zig or pin it in the manifest")
}

// installedZig returns the newest zig in the managed store. An unpinned
// module does not need one specific version, but a test or toolchain that
// installed zig in the store should not also have to put it on PATH.
func (m *Module) installedZig() string {
	root, err := m.compiler.ZigStoreRoot(m.zigHome)
	if err != nil || root == "" {
		return ""
	}
	versions, err := store.List(root)
	if err != nil || len(versions) == 0 {
		return ""
	}
	sort.Slice(versions, func(i, j int) bool {
		return module.CompareVersions(versions[i], versions[j]) < 0
	})
	path, _ := store.Installed(root, versions[len(versions)-1])
	return path
}

// compileZigRuntime builds zig/rt_float.zig (already written under dir) into
// one object for target t. ReleaseSafe keeps bounds and overflow checks on, so
// a broken bignum or digit-buffer invariant traps deterministically instead of
// corrupting the stack, which is what the port is for. -fno-stack-check matches
// the C runtime objects (which carry no probes either) and keeps freestanding
// archives from referencing compiler-rt's __zig_probe_stack. -fno-builtin
// expands the runtime's own memory loops instead of emitting memcpy, memmove
// or memset calls that a freestanding archive has no libc to satisfy. -fstrip
// drops the DWARF that would otherwise embed the temp directory and break
// --reproducible builds. A position-independent object is not requested for
// wasm32, where it would import __memory_base/__table_base (the C compile
// path skips -fPIE for the same reason).
func compileZigRuntime(m *Module, cc []string, t buildconfig.Target, srcDir, dir string, env []string, stderr io.Writer) (zigRuntime, error) {
	zig, err := zigCompilerFor(m, cc)
	if err != nil {
		return zigRuntime{}, err
	}
	if t.MobileHosted() {
		if err := hideZigExports(filepath.Join(srcDir, "zig", "rt_float.zig")); err != nil {
			return zigRuntime{}, err
		}
	}
	out := filepath.Join(dir, "rt_float.o")
	args := []string{"build-obj", "-OReleaseSafe", "-fno-compiler-rt", "-fno-builtin", "-fno-stack-check", "-fstrip", "-ffunction-sections", "-fdata-sections"}
	if t.PositionIndependent() {
		args = append(args, "-fPIC")
	}
	if t.Archive() {
		// A bare target has no unwinder, and arm's table entries need
		// compiler-rt's __aeabi_unwind_cpp_pr* helpers; the C compile path
		// passes the same pair for bare arm.
		args = append(args, "-fno-unwind-tables")
	}
	if triple := t.CompileTriple(); triple != "" {
		args = append(args, "-target", triple)
	}
	run := func(emit string) error {
		full := append(append([]string{}, args...), "-femit-bin="+emit, filepath.Join(srcDir, "zig", "rt_float.zig"))
		cmd := exec.Command(zig, full...)
		cmd.Dir = dir
		cmd.Stderr = stderr
		if env != nil {
			cmd.Env = env
		}
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("compile the Zig float runtime: %w", err)
		}
		return nil
	}
	// zig never caches a build-obj, so a build on the shared source dir keeps the object in the runtime cache too.
	if cache, ok := m.runtimeCache(); ok && srcDir != dir && env == nil && !t.MobileHosted() {
		if ident, err := zigIdentity(zig); err == nil {
			key := rtcache.Key(ident, strings.Join(args, "\x01"), runtimeSourceKey(llgen.RuntimeZigFiles()))
			cached, err := cache.Publish("float", key, func(stage string) error { return run(filepath.Join(stage, "rt_float.o")) })
			if err != nil {
				return zigRuntime{}, err
			}
			return zigRuntime{object: filepath.Join(cached, "rt_float.o"), compiler: zig}, nil
		}
	}
	if err := run(out); err != nil {
		return zigRuntime{}, err
	}
	return zigRuntime{object: out, compiler: zig}, nil
}

// RuntimeZigVersion is the version of the zig that builds the float runtime
// for m, using the same resolution as a build: the pinned or on-PATH zig, or
// an installed managed-store zig when the C compiler is not zig.
func RuntimeZigVersion(m *Module) (string, error) {
	cc, err := CCompilerFor(m)
	if err != nil {
		return "", err
	}
	path, err := zigCompilerFor(m, cc)
	if err != nil {
		return "", err
	}
	return link.ZigVersionOf([]string{path}), nil
}

// deviceZigVersion marks a console build compiled by a plain clang, whose flags and triple differ from zig's.
func deviceZigVersion(t buildconfig.Target, cc []string, zrt zigRuntime) string {
	v := zigRuntimeVersion(cc, zrt)
	if t.Device() && !link.IsZig(cc) {
		v += "+clang"
	}
	return v
}

// zigRuntimeVersion is the zig version the fingerprint records: the C
// compiler's when it is zig, else the zig that built the float object.
func zigRuntimeVersion(cc []string, zrt zigRuntime) string {
	if v := link.ZigVersionOf(cc); v != "" {
		return v
	}
	return link.ZigVersionOf([]string{zrt.compiler})
}

var zigExport = regexp.MustCompile(`(?m)^export fn (\w+)\(`)

// hideZigExports rewrites the written copy so a mobile archive keeps the float runtime private to the app;
// the shared source stays untouched so other targets are byte-identical.
func hideZigExports(path string) error {
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var names []string
	for _, m := range zigExport.FindAllSubmatch(src, -1) {
		names = append(names, string(m[1]))
	}
	out := zigExport.ReplaceAll(src, []byte("fn $1("))
	out = append(out, "\ncomptime {\n"...)
	for _, n := range names {
		out = append(out, fmt.Sprintf("    @export(&%s, .{ .name = %q, .visibility = .hidden });\n", n, n)...)
	}
	out = append(out, "}\n"...)
	return os.WriteFile(path, out, 0o644)
}
