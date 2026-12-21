package doc

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"kigumi/internal/base/errors"
	"kigumi/internal/base/fsx"
)

const manifestName = ".kigumi-doc-manifest.json"

type siteManifest struct {
	Files []string `json:"files"`
}

// Publish writes files under dir via a staging directory that validate checks
// before it goes live. A dir holding only a previous run's own output is
// replaced wholesale; a shared dir is updated path-by-path via its manifest.
func Publish(dir string, files map[string][]byte, validate func(stagingDir string) error) error {
	for name := range files {
		if !safeSitePath(name) {
			return fmt.Errorf("unsafe doc output path %q", name)
		}
	}
	full := withManifest(files)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return errors.WrapErr(err, "create doc output parent")
	}
	staging, err := os.MkdirTemp(filepath.Dir(dir), filepath.Base(dir)+".staging-*")
	if err != nil {
		return errors.WrapErr(err, "create doc staging directory")
	}
	defer os.RemoveAll(staging)
	for name, content := range full {
		p := filepath.Join(staging, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return errors.WrapErr(err, "create doc staging directory")
		}
		if err := fsx.WriteFileAtomic(p, content, 0o644); err != nil {
			return errors.WrapErr(err, "write staged doc page")
		}
	}
	if validate != nil {
		if err := validate(staging); err != nil {
			return err
		}
	}
	owned, hasManifest, err := readManifest(dir)
	if err != nil {
		return err
	}
	dedicated, err := isDedicated(dir, owned, hasManifest)
	if err != nil {
		return err
	}
	if dedicated {
		if err := os.Chmod(staging, outputMode(dir)); err != nil {
			return errors.WrapErr(err, "create doc staging directory")
		}
		return swapIn(dir, staging)
	}
	return overlay(dir, full, owned)
}

func manifestData(files map[string][]byte) []byte {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	b, _ := json.MarshalIndent(siteManifest{Files: names}, "", "  ")
	return append(b, '\n')
}

func withManifest(files map[string][]byte) map[string][]byte {
	full := make(map[string][]byte, len(files)+1)
	for k, v := range files {
		full[k] = v
	}
	full[manifestName] = manifestData(files)
	return full
}

func readManifest(dir string) ([]string, bool, error) {
	b, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, errors.WrapErr(err, "read doc manifest")
	}
	var m siteManifest
	if json.Unmarshal(b, &m) != nil {
		return nil, false, nil
	}
	for _, name := range m.Files {
		if !safeSitePath(name) {
			return nil, false, nil
		}
	}
	return m.Files, true, nil
}

func safeSitePath(name string) bool {
	if name == "" || name == "." || name == ".." || path.IsAbs(name) || strings.ContainsAny(name, "\\\x00") {
		return false
	}
	clean := path.Clean(name)
	return clean == name && !strings.HasPrefix(clean, "../")
}

// isDedicated reports whether dir can be replaced wholesale: it is absent,
// or every file in it is one a previous manifest recorded as ours.
func isDedicated(dir string, owned []string, hasManifest bool) (bool, error) {
	info, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return true, nil
		}
		return false, errors.WrapErr(err, "inspect doc output")
	}
	if !info.IsDir() {
		return false, nil
	}
	walkRoot := dir
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		walkRoot = real
	} else {
		return false, errors.WrapErr(err, "inspect doc output")
	}
	ownedSet := map[string]bool{manifestName: true}
	for _, o := range owned {
		ownedSet[o] = true
	}
	foreign := false
	err = filepath.WalkDir(walkRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel := filepath.ToSlash(mustRel(walkRoot, p))
		if !hasManifest || !ownedSet[rel] {
			foreign = true
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return false, errors.WrapErr(err, "inspect doc output")
	}
	return !foreign, nil
}

func outputMode(dir string) os.FileMode {
	if info, err := os.Stat(dir); err == nil {
		return info.Mode().Perm()
	}
	return 0o755
}

func swapIn(dir, staging string) error {
	aside, err := os.MkdirTemp(filepath.Dir(dir), filepath.Base(dir)+".replaced-*")
	if err != nil {
		return errors.WrapErr(err, "move previous doc output aside")
	}
	old := filepath.Join(aside, "previous")
	moved := false
	if _, err := os.Stat(dir); err == nil {
		if err := os.Rename(dir, old); err != nil {
			cleanupErr := os.RemoveAll(aside)
			if cleanupErr != nil {
				return errors.Join(errors.WrapErr(err, "move previous doc output aside"), errors.WrapErr(cleanupErr, "remove doc output aside"))
			}
			return errors.WrapErr(err, "move previous doc output aside")
		}
		moved = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		cleanupErr := os.RemoveAll(aside)
		if cleanupErr != nil {
			return errors.Join(errors.WrapErr(err, "inspect previous doc output"), errors.WrapErr(cleanupErr, "remove doc output aside"))
		}
		return errors.WrapErr(err, "inspect previous doc output")
	}
	if err := os.Rename(staging, dir); err != nil {
		var restoreErr error
		if moved {
			restoreErr = os.Rename(old, dir)
		}
		var errs []error
		errs = append(errs, errors.WrapErr(err, "publish doc site"))
		if restoreErr != nil {
			errs = append(errs, errors.WrapErr(restoreErr, "restore previous doc output"))
		} else if cleanupErr := os.RemoveAll(aside); cleanupErr != nil {
			errs = append(errs, errors.WrapErr(cleanupErr, "remove doc output aside"))
		}
		return errors.Join(errs...)
	}
	if err := os.RemoveAll(aside); err != nil {
		return errors.WrapErr(err, "remove previous doc output")
	}
	return nil
}

func overlay(dir string, full map[string][]byte, owned []string) error {
	names := make([]string, 0, len(full))
	for name := range full {
		if name != manifestName {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return errors.WrapErr(err, "create doc directory")
		}
		if err := fsx.WriteFileAtomic(p, full[name], 0o644); err != nil {
			return errors.WrapErr(err, "write doc page")
		}
	}
	sort.Strings(owned)
	for _, name := range owned {
		if _, ok := full[name]; ok || !safeSitePath(name) {
			continue
		}
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return errors.WrapErr(err, "remove stale doc page")
		}
		if err := removeEmptyParents(filepath.Dir(p), dir); err != nil {
			return err
		}
	}
	p := filepath.Join(dir, manifestName)
	if err := fsx.WriteFileAtomic(p, full[manifestName], 0o644); err != nil {
		return errors.WrapErr(err, "write doc manifest")
	}
	return nil
}

// removeEmptyParents removes dir and its ancestors up to (not including)
// root as long as each is empty.
func removeEmptyParents(dir, root string) error {
	root = filepath.Clean(root)
	dir = filepath.Clean(dir)
	for dir != root && dir != "." && dir != string(filepath.Separator) {
		rel, err := filepath.Rel(root, dir)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil
		}
		if err := os.Remove(dir); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if entries, readErr := os.ReadDir(dir); readErr == nil && len(entries) > 0 {
				return nil
			}
			return errors.WrapErr(err, "remove empty doc directory")
		}
		dir = filepath.Dir(dir)
	}
	return nil
}
