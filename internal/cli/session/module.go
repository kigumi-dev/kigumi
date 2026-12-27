package session

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/module"
)

// StdRoot resolves the std directory: --std, $KIGUMI_STD, ./std, one next to the executable, or the embedded copy.
func (s Session) StdRoot() string {
	if s.Std != "" {
		return s.Std
	}
	if env := os.Getenv("KIGUMI_STD"); env != "" {
		return env
	}
	candidates := []string{"std"}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "std"), filepath.Join(filepath.Dir(exe), "..", "std"))
	}
	for _, c := range candidates {
		if st, err := os.Stat(filepath.Join(c, "prelude")); err == nil && st.IsDir() {
			return c
		}
	}
	return embeddedStdRoot()
}

// Load reads the module root or entry file target under s.Policy; parse diagnostics go to errOut and end the command with 1.
func (s Session) Load(target string, test bool, errOut io.Writer) (*driver.Module, error) {
	return s.load(target, test, false, false, true, errOut)
}

// LoadWhole is Load for a command that describes the whole module even when the target names one entry file (doc, schema).
func (s Session) LoadWhole(target string, test bool, errOut io.Writer) (*driver.Module, error) {
	return s.load(target, test, false, true, true, errOut)
}

// LoadSettled is Load for a command that only needs the check outcome: an unchanged module answers from the package cache without parsing a source.
func (s Session) LoadSettled(target string, test bool, errOut io.Writer) (*driver.Module, error) {
	return s.load(target, test, true, false, true, errOut)
}

// LoadReport is Load for a command that renders the module's diagnostics
// itself, in the format the caller chose: it prints nothing and parses every
// reachable file so the diagnostics keep their structure. A module that does
// not parse comes back with HasParseErrors set instead of an error.
func (s Session) LoadReport(target string, test bool) (*driver.Module, error) {
	return s.load(target, test, false, false, false, nil)
}

func (s Session) load(target string, test, deferParse, whole, report bool, errOut io.Writer) (*driver.Module, error) {
	spec, err := resolveTargetSpec(target)
	if err != nil {
		return nil, err
	}
	tgt, err := s.Target()
	if err != nil {
		return nil, &exit.ValueError{Err: err}
	}
	m, err := driver.LoadModule(spec.root, driver.LoadOptions{Workspace: s.Workspace, DisplayPrefix: s.DisplayPrefix(spec.root), StdRoot: s.StdRoot(), Test: test, Entry: spec.entry, ScriptOnly: spec.scriptOnly, PackageDir: spec.packageDir, NoLocal: s.NoLocal || LocalOff(), Target: tgt, Policy: s.Policy(), ZigPath: ZigPath(), ZigHome: ZigHome(), Offline: s.Offline, VerifyPasses: VerifyPasses(), Compiler: CompilerOptions(), PackageCache: PackageCache(), DeferParse: deferParse, UnitCheck: deferParse && UnitCheck(), NoSettled: !UnitCheck(), LazyStd: UnitCheck(), AllOwnPackages: whole, SizeMin: s.SizeMin})
	if err != nil {
		return nil, errors.WrapErrf(err, "load module %s", diag.ShortPath(spec.root))
	}
	if report {
		if m.ReportDiagnostics(errOut) {
			return nil, exit.Code(1)
		}
		for _, v := range m.LoadWarnings() {
			fmt.Fprintf(errOut, "%s[%s]: %s\n", diag.Prefix("warning"), v.ID, v.Subject)
		}
	}
	return m, nil
}

// targetSpec is the module root and entry resolved for one command target,
// plus the root-relative package directory a directory target selects inside
// a module ("" for the whole module or a script).
type targetSpec struct {
	root       string
	entry      string
	scriptOnly bool
	packageDir string
}

// resolveTarget maps a command target to the module root, the root-relative entry file and whether it is a
// manifest-less script. A mod.kg module keeps package=directory; outside one, only the selected script file is a
// package file, so its siblings never join its package.
func resolveTarget(target string) (root, entry string, scriptOnly bool, err error) {
	spec, err := resolveTargetSpec(target)
	return spec.root, spec.entry, spec.scriptOnly, err
}

func resolveTargetSpec(target string) (targetSpec, error) {
	abs, err := CompilerOptions().Abs(target)
	if err != nil {
		return targetSpec{}, errors.WrapErrf(err, "resolve target %s", diag.ShortPath(target))
	}
	target = abs
	st, err := os.Stat(target)
	if err != nil {
		return targetSpec{}, errors.WrapErrf(err, "load module %s", diag.ShortPath(target))
	}
	if st.IsDir() {
		return resolveDirTargetSpec(target)
	}
	if !strings.HasSuffix(target, ".kg") {
		return targetSpec{}, &exit.ValueError{Err: errors.NewErrf("%s is not a .kg file or a directory", diag.ShortPath(target))}
	}
	return resolveFileTargetSpec(target)
}

// resolveFileTarget keeps a file under a mod.kg in that module; otherwise it is a script rooted where moduleRoot
// puts it, compiled on its own.
func resolveFileTarget(target string) (string, string, bool, error) {
	spec, err := resolveFileTargetSpec(target)
	return spec.root, spec.entry, spec.scriptOnly, err
}

func resolveFileTargetSpec(target string) (targetSpec, error) {
	root := moduleRoot(target)
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return targetSpec{}, errors.WrapErr(err, "resolve entry file")
	}
	_, hasMod := manifestRoot(filepath.Dir(target))
	return targetSpec{root: root, entry: filepath.ToSlash(rel), scriptOnly: !hasMod}, nil
}

// resolveDirTarget picks a directory's entry. Inside a module a package directory names main.kg or its only .kg
// file, as before; a directory with no single entry file selects its package subtree instead of the whole module.
// A manifest-less directory selects main.kg or its only script, and an ambiguous one is an error that asks for the
// file (or a mod.kg) rather than compiling every sibling.
func resolveDirTarget(dir string) (string, string, bool, error) {
	spec, err := resolveDirTargetSpec(dir)
	return spec.root, spec.entry, spec.scriptOnly, err
}

func resolveDirTargetSpec(dir string) (targetSpec, error) {
	if _, hasMod := manifestRoot(dir); !hasMod {
		entry, err := scriptEntry(dir)
		if err != nil {
			return targetSpec{}, err
		}
		if entry != "" {
			return targetSpec{root: dir, entry: entry, scriptOnly: true}, nil
		}
		// No .kg of its own: keep the package walk over subdirectories, as before.
		return targetSpec{root: dir}, nil
	}
	if module.IsModuleRoot(dir) {
		return targetSpec{root: dir}, nil
	}
	root, ok := manifestRoot(dir)
	if !ok {
		return targetSpec{root: dir}, nil
	}
	pkgDir, err := filepath.Rel(root, dir)
	if err != nil {
		return targetSpec{}, errors.WrapErr(err, "resolve package directory")
	}
	pkgDir = cleanPackageDir(pkgDir)
	target := packageEntry(dir)
	if !strings.HasSuffix(target, ".kg") {
		// An internal package with no single entry file (several .kg files and
		// no main.kg) keeps the enclosing module as its root but selects only
		// this package, not the whole module.
		return targetSpec{root: root, packageDir: pkgDir}, nil
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return targetSpec{}, errors.WrapErr(err, "resolve entry file")
	}
	return targetSpec{root: root, entry: filepath.ToSlash(rel), packageDir: pkgDir}, nil
}

func cleanPackageDir(dir string) string {
	clean := filepath.ToSlash(filepath.Clean(dir))
	if clean == "." {
		return ""
	}
	return clean
}

// scriptEntry names the one entry file directly in a manifest-less directory: main.kg first, else the only .kg
// that is a package file. "" means the directory has no package file of its own; several without main.kg return
// the ambiguity error.
func scriptEntry(dir string) (string, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.kg"))
	if err != nil {
		return "", err
	}
	var files []string
	for _, name := range names {
		if module.IsManifest(filepath.Base(name)) || filepath.Base(name) == driver.BuildFileName {
			continue
		}
		files = append(files, name)
	}
	for _, name := range files {
		if filepath.Base(name) == "main.kg" {
			return filepath.Base(name), nil
		}
	}
	switch len(files) {
	case 0:
		return "", nil
	case 1:
		return filepath.Base(files[0]), nil
	}
	return "", &exit.ValueError{Err: errors.NewErrf("%s has several .kg files and no main.kg; pass one file, or add mod.kg to make the directory a module", dir)}
}

// packageEntry turns a package directory inside a module (`cmd/app`) into main.kg or its only .kg file; anything else
// passes through. Only a manifest makes the enclosing directory a module here: a directory outside a mod.kg stays its
// own root.
func packageEntry(dir string) string {
	if module.IsModuleRoot(dir) {
		return dir
	}
	if _, ok := manifestRoot(dir); !ok {
		return dir
	}
	names, _ := filepath.Glob(filepath.Join(dir, "*.kg"))
	for _, n := range names {
		if filepath.Base(n) == "main.kg" {
			return n
		}
	}
	if len(names) == 1 && !module.IsManifest(filepath.Base(names[0])) {
		return names[0]
	}
	return dir
}

// manifestRoot walks up from dir to the nearest directory holding mod.kg.
func manifestRoot(dir string) (string, bool) {
	return module.FindManifestRoot(dir)
}

// moduleRoot is the nearest ancestor of entry holding mod.kg, else entry's own directory (script mode).
func moduleRoot(entry string) string {
	if root, ok := module.FindModuleRoot(filepath.Dir(entry)); ok {
		return root
	}
	return filepath.Dir(entry)
}

// InStd reports whether target is the std root or a path inside it.
func (s Session) InStd(target string) bool {
	std := s.StdRoot()
	if std == "" {
		return false
	}
	o := CompilerOptions()
	absStd, errS := o.Abs(std)
	absTarget, errT := o.Abs(target)
	if errS != nil || errT != nil {
		return false
	}
	rel, err := filepath.Rel(absStd, absTarget)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
