package driver

import (
	"fmt"
	"path/filepath"
	"strings"

	opdef "kigumi/internal/compiler/mir/ops"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/contract/schema"
)

// Check runs the semantic checker over a loaded module, adding a build's E1370.
func Check(m *Module) (*sem.Result, error) {
	if m.settled != nil {
		res := sem.ReplayResult(m.settled.Render, false)
		res.Snapshot()
		return res, nil
	}
	a, err := m.analyzeForCheck()
	if err != nil {
		return nil, err
	}
	if a.Prog != nil && !a.Res.HasErrors() {
		a.checkProvision(m.target)
	}
	if !a.Res.HasErrors() {
		m.storeSettled(a, a.Res.Render())
	}
	a.Snapshot()
	return a.Res, nil
}

// CheckOnly runs the checker and nothing after it: no MIR, no comptime
// evaluation, so an editor gets types and diagnostics quickly and never
// starts the VM. Files with parse errors are checked as far as their
// recovered trees allow.
func CheckOnly(m *Module) (*sem.Result, error) {
	res, err := checkOnly(m)
	if err != nil {
		return nil, err
	}
	res.Snapshot()
	return res, nil
}

// checkOnly is CheckOnly before publication: a caller that appends editor
// diagnostics still holds the builder.
func checkOnly(m *Module) (*sem.Result, error) {
	mod, err := m.semModule()
	if err != nil {
		return nil, err
	}
	res := sem.CheckWith(mod, schema.GenerateDerive)
	m.recordPackages(res, false)
	return res, nil
}

// Diagnostics renders every parse diagnostic in the module, skipping
// packages an explicit entry's build scope leaves out (buildScope). A
// Header package stays in scope regardless, like Std: an unimported one
// still owes its E994 skip warning, or it would silently disappear.
func (m *Module) Diagnostics() string {
	if m.settled != nil {
		return m.settled.ParseDiags
	}
	scope := m.buildScope()
	var sb strings.Builder
	for _, p := range m.Order {
		if m.skipPackages[p] {
			continue
		}
		pkg := m.Packages[p]
		if scope != nil && !pkg.Std && !pkg.Header && !scope[p] {
			continue
		}
		for _, t := range pkg.Files {
			sb.WriteString(renderTree(t))
		}
	}
	if len(m.manifestDiags) > 0 {
		var src diag.Sources
		if m.FileStore != nil {
			src = m.FileStore
		}
		sb.WriteString(diag.RenderAll(src, m.manifestDiags))
	}
	return sb.String()
}

// ParseDiags lists the parse diagnostics Diagnostics prints, in the same
// order, so a caller can render them itself.
func (m *Module) ParseDiags() []diag.Diagnostic {
	if m.settled != nil {
		return nil
	}
	scope := m.buildScope()
	var out []diag.Diagnostic
	for _, p := range m.Order {
		if m.skipPackages[p] {
			continue
		}
		pkg := m.Packages[p]
		if scope != nil && !pkg.Std && !pkg.Header && !scope[p] {
			continue
		}
		for _, t := range pkg.Files {
			out = append(out, t.Diags...)
		}
	}
	return append(out, m.manifestDiags...)
}

func renderTree(t *syntax.Tree) string {
	return diagRender(t)
}

// buildScope is the entry's transitive import closure; nil (no explicit
// entry) keeps every package in scope. Std is implicit, never imported.
func (m *Module) buildScope() map[string]bool {
	m.ensureParsed()
	if !m.ExplicitEntry || m.allOwn {
		return nil
	}
	start := m.entryPackage()
	if start == "" {
		return nil
	}
	scope := map[string]bool{start: true}
	queue := []string{start}
	for len(queue) > 0 {
		path := queue[0]
		queue = queue[1:]
		p, ok := m.Packages[path]
		if !ok {
			continue
		}
		for _, t := range p.Files {
			for _, imp := range importPaths(t) {
				if scope[imp] {
					continue
				}
				scope[imp] = true
				queue = append(queue, imp)
			}
		}
	}
	return scope
}

// semModule maps packages to the checker's view: std stubs form the "std"
// module, everything else the main module. A whole-module load gives each
// own package written as an executable (a cmd/ script, main.kg, or a file
// with `fn main`) its entry file; an explicit entry keeps only its selected
// package entry, and a library package gets no entry file at all. A package
// an explicit entry's build scope leaves out (a sibling cmd/* program, say)
// is dropped entirely.
func (m *Module) semModule() (*sem.Module, error) { return m.semModuleOf(nil) }

// semModuleOf is semModule restricted to the own packages keep accepts; std always stays.
func (m *Module) semModuleOf(keep func(path string) bool) (*sem.Module, error) {
	m.ensureParsed()
	if m.loadErr != nil {
		return nil, m.loadErr
	}
	mod := &sem.Module{Sources: m.fileStore(), Cancel: m.cancel, Name: m.Name, TestFiles: map[*syntax.Tree]bool{}}
	mod.ParseFailed = m.HasParseErrors()
	if m.target.Freestanding() {
		mod.Target = sem.Freestanding
	}
	mod.SessionCell = m.opts.SessionCell
	mod.Arch = m.target.Arch
	mod.PtrBits = m.target.Layout().PtrBits
	mod.Align64 = m.target.Layout().ScalarAlign(false, 64)
	mod.NoDefaultAllocator = m.target.NoDefaultAllocator()
	mod.Lint = m.Lint
	mod.RecoverableOnly = m.target.RecoverableOnly()
	mod.NoPlatform = !m.target.PlatformAvailable()
	mod.Console = m.target.Device()
	mod.BlockingProfile = m.target.BlockingExecutor
	mod.OS = m.target.OS
	mod.IsrContracts = opdef.IsrContracts
	mod.Interrupt = m.Manifest.Interrupt
	mod.DepInterrupt = m.depInterrupt
	mod.Deny = m.deny
	mod.LayerCeiling = m.ceiling
	mod.ArtifactName = m.artifactName
	mod.NestedModules = m.nestedModules
	mod.OffTarget = m.offTargetPkgs
	if m.Entry == "" {
		m.Entry = m.defaultEntry()
	}
	scope := m.buildScope()
	for _, path := range m.Order {
		if m.skipPackages[path] {
			continue
		}
		p := m.Packages[path]
		if scope != nil && !p.Std && !p.Header && !scope[path] {
			continue
		}
		if keep != nil && !p.Std && !keep(path) {
			continue
		}
		sp := &sem.Package{Path: p.Path, Files: p.Files, Std: p.Std, AllocNone: p.AllocNone, Header: p.Header, Module: p.Module, ImportPrefixes: p.ImportPrefixes, Unavailable: p.Unavailable}
		for t := range p.TestFiles {
			mod.TestFiles[t] = true
		}
		if p.Std {
			sp.Module = "std"
		}
		entryHere := m.ExplicitEntry && m.Entry != ""
		if entryHere {
			entryHere = false
			for _, t := range p.Files {
				if t.File.Name == m.Entry {
					entryHere = true
					break
				}
			}
		}
		cmdPkg := !p.Std && p.Module == "" && strings.HasPrefix(m.Rel(p.Path), "cmd/")
		// A whole-module package with main.kg prefers that file over another
		// explicit-main sibling, matching the directory target rule.
		var mainKgEntry *syntax.Tree
		if !p.Std && p.Module == "" && !cmdPkg && !m.ExplicitEntry && !entryHere {
			for _, t := range p.Files {
				if filepath.Base(t.File.Name) == "main.kg" && (t.HasTopLevelStatements() || t.HasExplicitMain()) {
					mainKgEntry = t
					break
				}
			}
		}
		for _, t := range p.Files {
			if m.Entry != "" && t.File.Name == m.Entry {
				sp.Entry = t
				continue
			}
			if entryHere || p.Std || p.Module != "" {
				continue
			}
			switch {
			case cmdPkg:
				// Every cmd/ package keeps its own script as an entry, so one
				// module can hold several programs (build.kg artifacts).
				if !t.HasTopLevelStatements() && !t.HasExplicitMain() {
					continue
				}
			case m.ExplicitEntry:
				continue
			case mainKgEntry != nil:
				if t != mainKgEntry {
					continue
				}
			default:
				// Outside cmd/, only main.kg or a top-level fn main makes a package executable.
				if !t.HasExplicitMain() {
					continue
				}
			}
			if sp.Entry != nil {
				return nil, fmt.Errorf("package %s has two script files: %s and %s", p.Path, sp.Entry.File.Name, t.File.Name)
			}
			sp.Entry = t
		}
		mod.Packages = append(mod.Packages, sp)
	}
	return mod, nil
}
