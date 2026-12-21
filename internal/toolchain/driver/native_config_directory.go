package driver

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"kigumi/internal/toolchain/artifact"
)

func recordedNativeDirectory(root string) ([]NativeContent, error) {
	root, err := nativeDirectoryPath("", root)
	if err != nil {
		return nil, err
	}
	active := map[string]bool{}
	external := map[string]bool{}
	digests := map[string]string{}
	var visit func(string) (string, error)
	visit = func(path string) (string, error) {
		if active[path] {
			return "", fmt.Errorf("cycle in recorded native SDK at %q", path)
		}
		if digest, ok := digests[path]; ok {
			return digest, nil
		}
		active[path] = true
		defer delete(active, path)
		info, err := os.Lstat(path)
		if err != nil {
			return "", err
		}
		h := sha256.New()
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				return "", err
			}
			external[resolved] = true
			digest, err := visit(resolved)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(h, "symlink %q %s\n", resolved, digest)
		case info.IsDir():
			entries, err := os.ReadDir(path)
			if err != nil {
				return "", err
			}
			for _, entry := range entries {
				digest, err := visit(filepath.Join(path, entry.Name()))
				if err != nil {
					return "", err
				}
				fmt.Fprintf(h, "%q %s %s\n", entry.Name(), entry.Type(), digest)
			}
		case info.Mode().IsRegular():
			digest, err := artifact.DigestFile(path)
			if err != nil {
				return "", err
			}
			digests[path] = digest
			return digest, nil
		default:
			return "", fmt.Errorf("recorded native input %q is not a regular file", path)
		}
		digest := fmt.Sprintf("%x", h.Sum(nil))
		digests[path] = digest
		return digest, nil
	}
	digest, err := visit(root)
	if err != nil {
		return nil, err
	}
	inputs := []NativeContent{{root, digest}}
	roots := make([]string, 0, len(external))
	for root := range external {
		roots = append(roots, root)
	}
	sort.Strings(roots)
	for _, root := range roots {
		inputs = append(inputs, NativeContent{root, digests[root]})
	}
	return inputs, nil
}
