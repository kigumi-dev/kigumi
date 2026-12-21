package ops

import (
	stdfmt "fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/base/errors"
	"kigumi/internal/base/fsx"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/module"
)

type FormatOptions struct {
	Paths       []string
	Write       bool
	Check       bool
	ModuleRoots bool
	Excluded    map[string]bool
}

func NewFormatOptions(paths []string, write, check bool) (FormatOptions, error) {
	opts := FormatOptions{Paths: paths, Write: write, Check: check}
	if opts.Check && opts.Write {
		return opts, &exit.UsageError{Err: errors.NewErr("--check and --write are incompatible")}
	}
	return opts, nil
}

func RunFormat(io session.IO, opts FormatOptions) error {
	paths, err := expandDirs(opts.Paths, opts.ModuleRoots)
	if err != nil {
		return err
	}
	if len(opts.Excluded) != 0 {
		filtered := paths[:0]
		for _, path := range paths {
			if !opts.Excluded[path] {
				filtered = append(filtered, path)
			}
		}
		paths = filtered
	}
	failed := false
	for _, path := range paths {
		if err := formatOne(io, path, opts.Write, opts.Check, len(paths) > 1); err != nil {
			failed = true
			// fmt reports one line per file instead of returning the first
			// error to exit.Execute, so it uses the shared error renderer.
			exit.PrintError(io.Err, err, false)
		}
	}
	if failed {
		return exit.Code(1)
	}
	return nil
}

// formatOne formats a single file. Its error is reported by the caller, which goes on to the next file.
func formatOne(io session.IO, path string, write, check, several bool) error {
	src, err := driver.Load(path)
	if err != nil {
		return errors.WrapErr(err, "read source")
	}
	out, err := driver.Format(src)
	if err != nil {
		return err
	}
	switch {
	case check:
		if out != string(src.Src) {
			return stdfmt.Errorf("%s: not formatted", path)
		}
	case write && path != "-":
		if err := fsx.WriteFileAtomic(path, []byte(out), 0o644); err != nil {
			return errors.WrapErrf(err, "write %s", path)
		}
	default:
		if several {
			if _, err := stdfmt.Fprintf(io.Out, "==> %s <==\n", path); err != nil {
				return errors.WrapErrf(err, "write %s", path)
			}
		}
		if _, err := stdfmt.Fprint(io.Out, out); err != nil {
			return errors.WrapErrf(err, "write %s", path)
		}
	}
	return nil
}

// expandDirs replaces each directory argument with the .kg files under
// it, so `kigumi fmt --check .` covers a module.
func expandDirs(paths []string, moduleRoots bool) ([]string, error) {
	var out []string
	for _, path := range paths {
		st, err := os.Stat(path)
		if err != nil || !st.IsDir() {
			out = append(out, path)
			continue
		}
		err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && p != path && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			if d.IsDir() && p != path && moduleRoots && (d.Name() == module.VendorDirName || module.IsModuleRoot(p)) {
				return filepath.SkipDir
			}
			if !d.IsDir() && strings.HasSuffix(p, ".kg") && !strings.HasSuffix(p, ".derived.kg") {
				out = append(out, p)
			}
			return nil
		})
		if err != nil {
			return nil, errors.WrapErrf(err, "walk %s", path)
		}
	}
	return out, nil
}
