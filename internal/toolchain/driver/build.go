package driver

import (
	"fmt"
	"io"

	"kigumi/internal/backend/llgen"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/artifact"
	buildconfig "kigumi/internal/toolchain/config"
)

type BuildStage string

const (
	StageResolving BuildStage = "resolving"
	StageBuilding  BuildStage = "building"
	StageLinking   BuildStage = "linking"
)

func reportBuildStage(fn func(BuildStage), stage BuildStage) {
	if fn != nil {
		fn(stage)
	}
}

// Compile type-checks and lowers m to MIR, returning the LLVM IR a default BuildWith for m's own target links.
func Compile(m *Module, stderr io.Writer) (string, bool, error) {
	return CompileWith(m, stderr, BuildOptions{Target: m.target})
}

// CompileWith is the IR BuildWith links under opts, Header records included, so --emit-llvm matches the binary.
func CompileWith(m *Module, stderr io.Writer, opts BuildOptions) (string, bool, error) {
	reportBuildStage(opts.Progress, StageBuilding)
	l, ok, err := compileLinked(m, stderr, opts, true)
	if ok && opts.Report != nil {
		*opts.Report = BuildReport{
			NativeInputs: l.m.NativeInputs,
			Linkage:      l.link,
			SizeMin:      opts.SizeMin,
			SectionGC:    sectionGC(l.t),
			LTO:          ltoEnabled(l.t, opts.SizeMin),
			Archive:      l.t.ArchiveOutput(),
		}
	}
	return l.code.IR, ok, err
}

// emitOptionsFor is the one Target -> llgen.EmitOptions mapping shared by
// IR dump (Compile), a normal build and the build graph (buildOnce).
func emitOptionsFor(t buildconfig.Target) llgen.EmitOptions {
	opts := llgen.EmitOptions{Freestanding: t.Archive(), Catch: wantsTaskCatch(t), AbiCheck: true, Layout: t.Layout()}
	if t.OS == "darwin" || t.OS == "ios" {
		opts.SymbolPrefix = "_"
	}
	if t.MobileHosted() {
		opts.Library = true
		opts.EntrySymbol = "kigumi_main"
	}
	if t.OS == "wasi" {
		opts.EntrySymbol = "__main_argc_argv"
	}
	return opts
}

type compiled struct {
	llgen.Output
	Reasons []CapabilityReason
	// Abi is the runtime fingerprint bound into the IR; empty until withRuntimeABI runs.
	Abi string
}

func compile(m *Module, stderr io.Writer, t buildconfig.Target, opts llgen.EmitOptions, root sem.EntityID, decl sem.DeclID) (compiled, bool, error) {
	if m.ReportDiagnostics(stderr) {
		return compiled{}, false, nil
	}
	a, err := analyzeEntry(m, root, decl)
	if err != nil {
		return compiled{}, false, err
	}
	if a.Res.HasErrors() {
		a.Snapshot()
		io.WriteString(stderr, a.Res.Render())
		return compiled{}, false, nil
	}
	if a.Prog.Entry == nil && (root != 0 || !decl.IsZero()) {
		return compiled{}, false, fmt.Errorf("entry function %d was not lowered", root)
	}
	reach := a.checkProvision(t)
	a.Snapshot()
	if a.Res.HasErrors() {
		io.WriteString(stderr, a.Res.Render())
		return compiled{}, false, nil
	}
	io.WriteString(stderr, a.Res.Render())
	opts.Reachable = reach
	m.stats.Emit++
	return compiled{Output: llgen.EmitProgram(a.Prog, opts), Reasons: capabilityReasons(reach, a.Res, t)}, true, nil
}

// BuildOptions selects the target; the zero value builds for the host.
type BuildOptions struct {
	Target buildconfig.Target
	// CFlags are extra C compiler/linker args (CLI passes KIGUMI_CFLAGS); only its compiler-shaped tokens reach the archive path.
	CFlags []string
	// LinkerScript, LinkFlags and Entry come from a build program's Artifact fields and apply to a hosted link only, never the archive path.
	LinkerScript string
	LinkFlags    []string
	Entry        string
	// Reproducible builds m twice under buildReproducible instead of once, for the --reproducible flag;
	// a COFF archive keeps the plain build's objects minus their debug sections and timestamp.
	Reproducible bool
	// Env (from shared.CCEnv) is the C compiler environment Reproducible's two internal builds run in; internal/toolchain/driver never reads the ambient env.
	Env []string
	// Link is the --link choice for an executable built for the host.
	Link LinkMode
	// SizeMin is --size-min: -Os, LTO, no unwind tables and a stripped executable.
	SizeMin bool
	// Root builds the function with this entity as the program's entry instead of main; 0 keeps main. The entity must come from this module's own check.
	Root sem.EntityID
	// Decl names that function by declaration instead, for a caller that read it from another check, whose ids can differ.
	Decl sem.DeclID
	// Report, when set, receives what the build resolved for the build summary.
	Report *BuildReport
	// Progress, when set, receives the build's high-level stages.
	Progress func(BuildStage)
	// pinCompDir and ccEnv are set only by buildReproducible's nested builds, for the cmd.Dir treatment buildArchive always uses; a plain build leaves both zero.
	pinCompDir bool
	ccEnv      []string
}

// Build links a host executable at exe.
func Build(m *Module, exe string, stderr io.Writer) (bool, error) {
	return BuildWith(m, exe, stderr, BuildOptions{})
}

// BuildWith writes the IR and runtime into a work directory and produces out: an executable, or for freestanding a kigumi_main static archive.
func BuildWith(m *Module, out string, stderr io.Writer, opts BuildOptions) (bool, error) {
	out, err := m.compiler.Abs(out)
	if err != nil {
		return false, err
	}
	reportBuildStage(opts.Progress, StageBuilding)
	if opts.Reproducible {
		return buildReproducible(m, out, stderr, opts)
	}
	return buildOnce(m, out, stderr, opts)
}

// buildReproducible is the --reproducible build: artifact.Reproduce runs buildOnce twice under isolated caches, each with the pinned
// compilation directory.
func buildReproducible(m *Module, out string, stderr io.Writer, opts BuildOptions) (bool, error) {
	return artifact.Reproduce(out, opts.Env, func(buildOut string, env []string) (bool, error) {
		once := opts
		once.Reproducible = false
		once.pinCompDir = true
		once.ccEnv = env
		if opts.Progress != nil {
			original, linked := opts.Progress, false
			once.Progress = func(stage BuildStage) {
				if stage == StageLinking {
					if linked {
						return
					}
					linked = true
				}
				original(stage)
			}
		}
		return buildOnce(m, buildOut, stderr, once)
	})
}

func analyzeEntry(m *Module, root sem.EntityID, decl sem.DeclID) (*Analysis, error) {
	if root == 0 && decl.IsZero() {
		return Analyze(m)
	}
	return analyzeRootOpen(m, root, decl)
}
