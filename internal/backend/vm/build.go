package vm

import (
	"fmt"
	"io"
	"sync"

	"kigumi/internal/compiler/mir"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/buildgraph"
)

const buildStepLimit = 2_000_000_000

// BuildOutputLimit is the total number of bytes one configure evaluation may
// write to stdout and stderr together.
const BuildOutputLimit = 64 << 10

type buildOutputBudget struct {
	mu    sync.Mutex
	used  int
	limit int
}

type buildOutputLimitError struct{ limit int }

func (e *buildOutputLimitError) Error() string {
	return fmt.Sprintf("build program output exceeded its %d KiB limit", e.limit>>10)
}

func (b *buildOutputBudget) writer(w io.Writer) io.Writer {
	if w == nil {
		w = io.Discard
	}
	return buildStreamWriter{budget: b, w: w}
}

type buildStreamWriter struct {
	budget *buildOutputBudget
	w      io.Writer
}

func (w buildStreamWriter) Write(p []byte) (int, error) {
	w.budget.mu.Lock()
	if w.budget.used+len(p) > w.budget.limit {
		w.budget.mu.Unlock()
		return 0, &buildOutputLimitError{limit: w.budget.limit}
	}
	w.budget.used += len(p)
	w.budget.mu.Unlock()
	n, err := w.w.Write(p)
	if err == nil && n < len(p) {
		err = io.ErrShortWrite
	}
	return n, err
}

// EvalBuild runs configure(b) in the sandbox and returns the graph it
// recorded. Configure's print and eprint output go to stdout and stderr;
// together they may write at most BuildOutputLimit bytes, and a writer
// failure or overrun aborts the evaluation. A failed Result or a panic
// becomes the error, after whatever output was already written.
func EvalBuild(prog *mir.Program, configure sem.EntityID, req buildgraph.Request, roots buildgraph.Roots, stdout, stderr io.Writer) (*buildgraph.Graph, error) {
	return evalBuild(prog, configure, req, roots, stdout, stderr, buildStepLimit, comptimeDepthLimit)
}

func evalBuild(prog *mir.Program, configure sem.EntityID, req buildgraph.Request, roots buildgraph.Roots, stdout, stderr io.Writer, stepLimit, depthLimit int) (*buildgraph.Graph, error) {
	budget := &buildOutputBudget{limit: BuildOutputLimit}
	m := newMachine(prog, Options{Sandbox: true, SandboxWhat: "build program", StepLimit: stepLimit, DepthLimit: depthLimit}, budget.writer(stdout), budget.writer(stderr))
	g := &buildgraph.Graph{Request: req, Artifacts: []*buildgraph.Artifact{}, Roots: roots.Roots, Host: roots.Host}
	m.sh.graph = g
	var failure string
	cerr := m.catchAtUser(func() {
		res := m.deref(m.call(prog.ByEnt[configure], []*obj{mkOpaque("build.Builder", g)}))
		if res != nil && res.k == kVariant && res.ent == m.variantOf(m.r.Types.ResultEnt(), "Err") {
			failure = m.display(m.errorMessage(res.fields[0]))
		}
	})
	if p, ok := cerr.(*Panic); ok {
		if site := p.Site.Text(); site != "" {
			return nil, fmt.Errorf("%s at %s", p.Msg, site)
		}
		return nil, fmt.Errorf("%s", p.Msg)
	}
	if cerr != nil {
		return nil, cerr
	}
	if failure != "" {
		return nil, fmt.Errorf("configure failed: %s", failure)
	}
	return g, nil
}

// provenance is the module and package of the nearest caller outside
// std, so a std/build helper records who asked for the step.
func (m *Machine) provenance() buildgraph.Provenance {
	for i := len(m.stack) - 1; i >= 0; i-- {
		f := m.stack[i]
		if f.Ent == 0 {
			continue
		}
		pkg := m.r.Packages[m.r.Entity(f.Ent).Pkg]
		if !pkg.Std {
			return buildgraph.Provenance{Module: pkg.Module, Package: pkg.Path}
		}
	}
	return buildgraph.Provenance{}
}

func (m *Machine) currentGraph() *buildgraph.Graph {
	if m.sh.graph == nil {
		m.abort("std/build is only available to a build program run by `kigumi build`")
	}
	return m.sh.graph
}

// graphOf checks that a Builder value is this build program's capability.
func (m *Machine) graphOf(v *obj) *buildgraph.Graph {
	g := m.currentGraph()
	if d := m.deref(v); d.k != kOpaque || d.opaqueData() != any(g) {
		m.abort("not the build capability of this build program")
	}
	return g
}

func (m *Machine) handleOf(v *obj, kind string) int {
	d := m.deref(v)
	if d.k != kOpaque || d.opaqueOp() != kind {
		m.abort(fmt.Sprintf("expected a %s handle, got %s", kind, m.display(d)))
	}
	return d.opaqueData().(int)
}
