package driver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/zig"
	"kigumi/internal/toolchain/zig/fetch"
	"kigumi/internal/toolchain/zig/store"
)

// ResolveZig resolves zig per zig.ForModule's order (store, explicit,
// PATH); an unsatisfied pin fetches it on demand unless m.offline (E1563).
func (m *Module) ResolveZig() (string, error) {
	storeRoot, _ := m.compiler.ZigStoreRoot(m.zigHome)
	want := m.Manifest.ZigVersion()
	r := zig.ForModule(m.compiler.ToolLookup(), storeRoot, m.explicitZig, want)
	switch {
	case r.Want == "":
		return r.Path, r.Err
	case r.Err == nil && !r.Mismatch:
		return r.Path, nil
	case r.Source == "$KIGUMI_ZIG" && r.Err != nil && r.Path == "":
		return "", m.zigPinError(sem.ZigMissing, want, r.Err.Error())
	case r.Source == "$KIGUMI_ZIG" && r.Err != nil:
		return "", m.zigPinError(sem.ZigVersionUnknown, r.Path, r.Err.Error(), want)
	case r.Source == "$KIGUMI_ZIG" && r.Mismatch:
		return "", m.zigPinError(sem.ZigVersionMismatch, r.Path, r.Version, want)
	case m.offline:
		return "", m.zigPinError(sem.ZigOfflineUnresolved, want, want)
	}
	path, err := m.fetchZigOnDemand(storeRoot, want)
	if err != nil {
		return "", m.zigPinError(sem.ZigFetchUnavailable, want, err.Error(), want)
	}
	return path, nil
}

// fetchZigOnDemand installs want into storeRoot via internal/toolchain/zig/fetch,
// noting it on m.zigNotice (os.Stderr by default) first.
func (m *Module) fetchZigOnDemand(storeRoot, want string) (string, error) {
	if storeRoot == "" {
		return "", fmt.Errorf("no zig store directory: CompilerOptions.Home is empty")
	}
	notice := m.zigNotice
	if notice == nil {
		notice = os.Stderr
	}
	fmt.Fprintf(notice, "kigumi: zig %s is pinned but not installed; fetching it now\n", want)
	if _, err := fetch.InstallRelease(fetch.Options{IndexURL: m.zigIndexURL, StoreRoot: storeRoot, Version: want, Stderr: notice, PublicKey: m.zigPublicKey, Lookup: m.compiler.ToolLookup()}); err != nil {
		return "", err
	}
	path, ok := store.Installed(storeRoot, want)
	if !ok {
		return "", fmt.Errorf("zig %s was installed but is not where the store expects it", want)
	}
	return path, nil
}

// zigPinError points the error at the manifest's `zig`/`Zig` field; args
// split across c's message and help holes the same way a sem.Result diagnostic's do.
func (m *Module) zigPinError(c sem.Code, args ...any) error {
	msg, help := sem.FillCode(c, args...)
	name, path := module.ManifestName, filepath.Join(m.Root, module.ManifestName)
	if m.ScriptFile != "" {
		name, path = filepath.Base(m.ScriptFile), filepath.Join(m.Root, filepath.FromSlash(m.ScriptFile))
	}
	if m.opts.Workspace != nil && m.opts.Workspace.Context.Toolchain.Zig.Version != "" {
		path = m.opts.Workspace.Context.File
		name = filepath.Base(path)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%s: %s: %s", path, c.Name, msg)
	}
	f := token.NewFile(name, src)
	span := m.Manifest.Toolchain.Zig.Span
	if span.Start == 0 && span.End == 0 {
		span = m.Manifest.Toolchain.Span
	}
	d := diag.Errorf(diag.At(f, span), msg).WithHelp(help)
	d.Code = c.Num
	return fmt.Errorf("%s: %s", path, diag.RenderAll(f, []diag.Diagnostic{d}))
}

// CCompilerFor is buildOnce's C compiler: m's pinned zig when its manifest
// declares one, otherwise the plain zig-then-clang search (CCompiler).
func CCompilerFor(m *Module) ([]string, error) {
	path, err := m.ResolveZig()
	if err != nil {
		return nil, err
	}
	if path != "" {
		return []string{path, "cc"}, nil
	}
	return m.compiler.CCompiler(), nil
}

// noCCompilerError adds the unpinned-store hint when the module has no zig pin to read the store with.
func noCCompilerError(m *Module) error {
	const msg = "no C compiler found (need zig or clang)"
	if m.Manifest.ZigVersion() != "" {
		return errors.New(msg)
	}
	storeRoot, _ := m.compiler.ZigStoreRoot(m.zigHome)
	if hint := zig.UnpinnedStoreHint(storeRoot); hint != "" {
		return fmt.Errorf("%s\n%s", msg, hint)
	}
	return errors.New(msg)
}
