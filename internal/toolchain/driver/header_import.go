package driver

import (
	"fmt"
	"path/filepath"
	"strings"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/interop/cheader"
	"kigumi/internal/lang/diag"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
)

// HeaderCacheDir is where imported headers' generated packages are cached
// (cheader.Import), separate from module.CacheDir's fetched-module tree.
func HeaderCacheDir(o buildconfig.CompilerOptions) (string, error) {
	dir, err := o.CacheRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "kigumi", "cheader"), nil
}

// addHeaders imports each Header record of mf, resolved against dir, as the package
// `c/<package>`; a header with unsupported constructs still imports what it can.
func (m *Module) addHeaders(dir string, mf module.ModFile) error {
	var headers []module.HeaderImport
	for _, h := range mf.Headers {
		if m.nativeWhen(h.When) {
			headers = append(headers, h)
		}
	}
	if len(headers) == 0 {
		return nil
	}
	zigPath, err := m.ResolveZig()
	if err != nil {
		return err
	}
	if zigPath == "" {
		return fmt.Errorf("zig not found (needed to import %s's Header records); install zig or remove them", module.DisplayName(mf))
	}
	cacheDir, err := HeaderCacheDir(m.compiler)
	if err != nil {
		return err
	}
	for _, h := range headers {
		headerPath := filepath.Join(dir, filepath.FromSlash(h.Path))
		if !withinSandbox([]string{dir}, headerPath) {
			return fmt.Errorf("%s: Header path %q resolves outside the module", mf.Name, h.Path)
		}
		input, err := m.nativeCompileOptions(dir, module.NativeOptions{When: h.When, Sysroot: h.Sysroot, Include: h.Include, Define: h.Define})
		if err != nil {
			return fmt.Errorf("Header %s: %w", h.Path, err)
		}
		if h.Config != "" {
			recorded, err := m.recordedNativeConfig(dir, h.Config, false)
			if err != nil {
				return fmt.Errorf("Header %s: %w", h.Path, err)
			}
			if input.Sysroot != "" && recorded.Sysroot != "" && input.Sysroot != recorded.Sysroot {
				return fmt.Errorf("Header config and declaration use conflicting sysroots")
			}
			if input.Sysroot == "" {
				input.Sysroot = recorded.Sysroot
			}
			input.Config = recorded.Config
			input.CFlags = append(recorded.CFlags, input.CFlags...)
			input.Inputs = append(recorded.Inputs, input.Inputs...)
		}
		useGlobalSysroot := m.compiler.Sysroot != "" && m.target.Mobile() && !hasSysrootFlag(input.CFlags)
		input.CFlags = withCompilerSysroot(m.compiler, m.target, input.CFlags)
		input.Kind, input.Path, input.Module, input.Package = "header", headerPath, mf.Name, "c/"+h.Package
		roots := nativeIncludeRoots(input.Inputs)
		if useGlobalSysroot {
			roots = append(roots, m.compiler.Sysroot)
		}
		res, err := m.importHeader(cheader.Options{
			CFlags:       input.CFlags,
			IncludeRoots: roots,
			ZigPath:      zigPath,
			ABI:          cheader.ABIForLayout(m.target.Layout()),
			HeaderPath:   headerPath,
			Root:         dir,
			Abs:          m.compiler.Abs,
			CacheDir:     cacheDir,
		}, h.Path)
		if err != nil {
			return fmt.Errorf("importing %s (%s): %w", h.Path, h.Package, err)
		}
		for _, source := range res.Manifest.Sources {
			input.Inputs = append(input.Inputs, NativeContent{source.Path, source.Sha256})
		}
		m.appendNativeOptions(input)
		if err := m.loadHeaderPackage(h, res); err != nil {
			return err
		}
	}
	return nil
}

// loadHeaderPackage registers one imported header's generated source as the package
// `c/<package>`, loading it like any other package file.
func (m *Module) loadHeaderPackage(h module.HeaderImport, res cheader.Result) error {
	pkgPath := "c/" + h.Package
	genDir := filepath.Dir(res.CachePath)
	if err := m.loadPackage(genDir, pkgPath, pkgPath, false, false); err != nil {
		return err
	}
	pkg, ok := m.Packages[pkgPath]
	if !ok {
		return nil
	}
	pkg.Header = true
	pkg.AllocNone = h.Alloc == "none"
	if len(res.Skipped) == 0 {
		return nil
	}
	f := pkg.Files[0]
	n := len(res.Skipped)
	msg := sem.FillTemplate(sem.HeaderImportSkipped.Template, h.Path, n, sem.Plural(n), strings.Join(res.Skipped, "; "))
	// LineSpan(1) is a valid (zero-length) span even for a header that
	// imported nothing at all, since Generate then writes an empty file.
	warning := diag.Warnf(diag.At(f.File, f.File.LineSpan(1)), msg).WithHelp(sem.HeaderImportSkipped.Help)
	warning.Code = sem.HeaderImportSkipped.Num
	f.Diags = append(f.Diags, warning)
	return nil
}
