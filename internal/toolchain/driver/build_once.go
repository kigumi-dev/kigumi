package driver

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"kigumi/internal/backend/llgen"
	"kigumi/internal/toolchain/artifact"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/audit"
	"kigumi/internal/toolchain/native/link"
)

// wasi-libc's setjmp.h needs exception handling and a wasm backend has no jump of its own, so wasm keeps task panics fatal.
func wantsTaskCatch(t buildconfig.Target) bool {
	if t.OS == "wasi" {
		return false
	}
	return !t.Archive() || bareJumpTarget(t)
}

// Only the x86 backends lower __builtin_setjmp, the one jump that needs no libc.
func bareJumpTarget(t buildconfig.Target) bool {
	return t.Archive() && (t.Arch == "amd64" || t.Arch == "386")
}

// buildOnce is BuildWith's single-build implementation; buildReproducible
// calls it twice with pinCompDir and ccEnv set.
func buildOnce(m *Module, out string, stderr io.Writer, opts BuildOptions) (bool, error) {
	l, ok, err := compileLinked(m, stderr, opts, false)
	if err != nil || !ok {
		return ok, err
	}
	reportBuildStage(opts.Progress, StageLinking)
	m, code, t, linkage, cc, cflags, lflags := l.m, l.code, l.t, l.link, l.cc, l.cflags, l.lflags
	if err := checkMobileSysroot(t, cflags); err != nil {
		return false, err
	}
	if opts.Report != nil {
		*opts.Report = BuildReport{
			NativeInputs: m.NativeInputs,
			Linkage:      linkage,
			SizeMin:      opts.SizeMin,
			SectionGC:    sectionGC(t),
			LTO:          ltoEnabled(t, opts.SizeMin),
			Archive:      t.ArchiveOutput(),
		}
	}
	dir, err := os.MkdirTemp("", "kigumi-build")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	compiler := m.compiler
	if opts.pinCompDir {
		compiler.PrefixMaps = append(reproduciblePrefixMaps(m, dir), compiler.PrefixMaps...)
	}
	ll := filepath.Join(dir, "module.ll")
	if err := os.WriteFile(ll, []byte(code.IR), 0o644); err != nil {
		return false, err
	}
	inputs := []string{ll}
	if code.CShim != "" {
		shim := filepath.Join(dir, "kigumi_shim.c")
		if err := os.WriteFile(shim, []byte(code.CShim), 0o644); err != nil {
			return false, err
		}
		inputs = append(inputs, shim)
	}
	var weakInputs []string
	cached := cachesRuntime(t, cc, cflags, opts)
	rtDir, err := stageRuntime(m, t, dir, opts)
	if err != nil {
		return false, err
	}
	for _, f := range llgen.RuntimeFiles(t.Sys, t.OS) {
		if strings.HasSuffix(f.Name, ".c") && !cached {
			path := filepath.Join(rtDir, f.Name)
			if t.MobileHosted() && f.Name == "rt_sys_weak.c" {
				weakInputs = append(weakInputs, path)
			} else {
				inputs = append(inputs, path)
			}
		}
	}
	zrt, err := compileZigRuntime(m, cc, t, rtDir, dir, opts.ccEnv, stderr)
	if err != nil {
		return false, err
	}
	inputs = append(inputs, zrt.object)
	native, err := m.compileNativeSources(compiler, dir, cflags, opts, stderr)
	if err != nil {
		return false, err
	}
	inputs = append(inputs, native...)
	inputs = append(inputs, weakInputs...)
	args := append(append(cc[1:], "-Wno-override-module"), codegenFlags(t, opts.SizeMin)...)
	zig := link.IsZig(cc)
	if triple := t.CompileTripleFor(zig); triple != "" {
		args = append(args, "-target", triple)
	}
	args = append(args, t.DeviceFlags(zig)...)
	if t.Freestanding() {
		args = append(args, "-nostdlib")
	}
	if sectionGC(t) {
		args = append(args, "-ffunction-sections", "-fdata-sections")
	}
	defs := append(runtimeDefines(t, code), code.StdOps...)
	if cached {
		defs = append(runtimeDefines(t, code), stdDynamicDefs(code.StdOps)...)
	}
	for _, def := range defs {
		args = append(args, "-D"+def)
	}
	args = append(args, abiDefine(code.Abi))
	if t.COFF() {
		// No CRT to supply __chkstk; raise its threshold out of reach instead.
		args = append(args, "-mstack-probe-size=1048576")
	}
	if cached {
		compileFlags, _, err := splitArchiveCFlags(cflags)
		if err != nil {
			return false, err
		}
		objs, err := runtimeObjects(m, cc, append(append([]string{}, args...), compileFlags...), rtDir, llgen.RuntimeFiles(t.Sys, t.OS))
		if err != nil {
			return false, err
		}
		inputs = append(inputs, objs...)
	}
	if t.ArchiveOutput() {
		compileFlags, _, err := splitArchiveCFlags(cflags)
		if err != nil {
			return false, err
		}
		args = append(args, compileFlags...)
		if !t.MobileHosted() && t.PositionIndependent() {
			// A wasm object compiled position-independent imports __memory_base and __table_base from the linker.
			args = append(args, "-fPIE")
		}
		fp := CurrentFingerprint(t, deviceZigVersion(t, cc, zrt))
		withProvenance(&fp, m, t, code)
		artifact.ReportStale(out, fp, stderr)
		return artifact.PublishWithFingerprint(out, fp, func(staged string) error {
			built, err := buildArchive(compiler, cc, args, inputs, dir, staged, opts.ccEnv, stderr, opts.pinCompDir && t.COFF(), t.MobileHosted())
			if err != nil || !built {
				return err
			}
			if !t.Archive() {
				return nil
			}
			ar, err := link.Archiver(m.compiler, cc)
			if err != nil {
				return err
			}
			return audit.Archive(m.compiler, ar, staged, out, llgen.FreestandingSymbols(t.Arch), m.Manifest.Embedder)
		})
	}
	fp := CurrentFingerprint(t, deviceZigVersion(t, cc, zrt))
	withProvenance(&fp, m, t, code)
	return artifact.PublishWithFingerprint(out, fp, func(staged string) error {
		return hostLink{m: m, compiler: compiler, cc: cc, args: args, inputs: inputs, dir: dir, opts: opts, t: t, link: linkage, cflags: cflags, lflags: lflags, stderr: stderr}.run(staged)
	})
}

// stdDynamicDefs keeps the keyed-dispatch macro among the per-op ones a cached runtime drops.
func stdDynamicDefs(stdOps []string) []string {
	var defs []string
	for _, d := range []string{"KIGUMI_STD_DYNAMIC", "KIGUMI_STD_PERFN"} {
		if slices.Contains(stdOps, d) {
			defs = append(defs, d)
		}
	}
	return defs
}
