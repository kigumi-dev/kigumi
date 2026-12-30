package driver

import (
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

// ResolveZig resolves zig per zig.ForModule's order (KIGUMI_ZIG, managed
// store); a version missing from the store is fetched on demand unless
// m.offline (E1563).
func (m *Module) ResolveZig() (string, error) {
	storeRoot, _ := m.compiler.ZigStoreRoot(m.zigHome)
	pin := m.Manifest.ZigVersion()
	r := zig.ForModule(storeRoot, m.explicitZig, pin)
	want := r.Want
	switch {
	case r.Source == "$KIGUMI_ZIG" && r.Err != nil && r.Path == "":
		return "", m.zigPinError(sem.ZigMissing, want, r.Err.Error())
	case r.Source == "$KIGUMI_ZIG" && r.Err != nil:
		return "", m.zigPinError(sem.ZigVersionUnknown, r.Path, r.Err.Error(), want)
	case r.Source == "$KIGUMI_ZIG" && r.Mismatch:
		return "", m.zigPinError(sem.ZigVersionMismatch, r.Path, r.Version, want)
	case r.Path != "":
		return r.Path, nil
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

// CCompilerFor is buildOnce's C compiler: KIGUMI_CC when set, else `zig cc` from ResolveZig, unless an unpinned module was given CCompilerArgv.
func CCompilerFor(m *Module) ([]string, error) {
	if m.compiler.CC != "" {
		if st, err := os.Stat(m.compiler.CC); err != nil || st.IsDir() {
			return nil, fmt.Errorf("KIGUMI_CC=%s is not a usable C compiler binary", m.compiler.CC)
		}
		return []string{m.compiler.CC}, nil
	}
	if len(m.compiler.CCompilerArgv) > 0 && m.Manifest.ZigVersion() == "" && m.explicitZig == "" {
		return m.compiler.CCompiler(), nil
	}
	path, err := m.ResolveZig()
	if err != nil {
		return nil, err
	}
	return []string{path, "cc"}, nil
}
