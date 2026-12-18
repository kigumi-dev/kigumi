package driver

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"kigumi/internal/toolchain/artifact"
)

type NativeContent struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
}

func nativeDirectoryPath(root, path string) (string, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, filepath.FromSlash(path))
		if !withinSandbox([]string{root}, path) {
			return "", fmt.Errorf("native path %q resolves outside the module; declare the external SDK directory with an absolute path", path)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("native directory %q: %w", path, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("native path %q is not a directory; use an include, library or SDK directory", path)
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return path, nil
}

func (m *Module) nativeDirectory(root, path string) (NativeContent, error) {
	path, err := nativeDirectoryPath(root, path)
	if err != nil {
		return NativeContent{}, err
	}
	if digest, ok := m.nativeDigests[path]; ok {
		return NativeContent{path, digest}, nil
	}
	digest, err := nativeDirectoryDigest(path)
	if err != nil {
		return NativeContent{}, err
	}
	if m.nativeDigests == nil {
		m.nativeDigests = map[string]string{}
	}
	m.nativeDigests[path] = digest
	return NativeContent{path, digest}, nil
}

func nativeDirectoryDigest(root string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%q %s\n", filepath.ToSlash(rel), entry.Type())
		switch {
		case entry.IsDir():
			return nil
		case entry.Type()&os.ModeSymlink != 0:
			if !withinSandbox([]string{root}, path) {
				return fmt.Errorf("native directory %q contains a symlink outside it: %s; declare a self-contained SDK directory", root, rel)
			}
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "%q\n", link)
			return nil
		case !entry.Type().IsRegular():
			return fmt.Errorf("native input %q is not a regular file", path)
		}
		digest, err := artifact.DigestFile(path)
		if err != nil {
			return err
		}
		fmt.Fprintln(h, digest)
		return nil
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func nativeInputDigest(inputs []NativeInput) string {
	if len(inputs) == 0 {
		return ""
	}
	h := sha256.New()
	json.NewEncoder(h).Encode(inputs)
	return fmt.Sprintf("%x", h.Sum(nil))
}
