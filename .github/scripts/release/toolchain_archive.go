package main

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

func toolchainBinarySize(file, binary string) (int64, error) {
	f, err := os.Open(file)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, err
	}
	defer gz.Close()
	limited := &io.LimitedReader{R: gz, N: maxToolchainBytes*5/4 + (2 << 20)}
	tr := tar.NewReader(limited)
	seen := map[string]bool{}
	var binarySize, total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, err
		}
		name := strings.TrimSuffix(strings.TrimPrefix(h.Name, "./"), "/")
		if name == "" || name == "." || strings.ContainsAny(name, "\\:") || path.Clean(name) != name || path.IsAbs(name) || strings.HasPrefix(name, "../") || seen[name] {
			return 0, fmt.Errorf("unsafe or duplicate archive entry %q", h.Name)
		}
		seen[name] = true
		if h.Typeflag == tar.TypeDir && !strings.Contains(name, "/") {
			continue
		}
		base := path.Base(name)
		if h.Typeflag != tar.TypeReg || strings.Count(name, "/") > 1 || !toolchainFile(base, binary) {
			return 0, fmt.Errorf("unexpected archive entry %q", h.Name)
		}
		if h.Size < 0 || h.Size > maxToolchainBytes || total+h.Size > maxToolchainBytes*5/4+(1<<20) {
			return 0, fmt.Errorf("archive expands beyond the toolchain size limit")
		}
		total += h.Size
		if base == binary {
			if binarySize != 0 || h.Size == 0 {
				return 0, fmt.Errorf("archive must contain exactly one nonempty %s", binary)
			}
			binarySize = h.Size
		}
		if _, err := io.Copy(io.Discard, tr); err != nil {
			return 0, err
		}
	}
	// The installer counts the second tar end block as part of the trailer.
	const maxTrailer = (1 << 20) - 512
	trailer, err := io.Copy(io.Discard, io.LimitReader(limited, maxTrailer+1))
	if err != nil {
		return 0, err
	}
	if trailer > maxTrailer {
		return 0, fmt.Errorf("archive trailer exceeds the install limit")
	}
	if limited.N == 0 || binarySize == 0 || total > binarySize*5/4+(1<<20) {
		return 0, fmt.Errorf("missing binary or archive exceeds the install expansion limit")
	}
	return binarySize, nil
}

func toolchainFile(name, binary string) bool {
	switch name {
	case binary, "LICENSE", "LICENSE.txt", "LICENSE.md", "README", "README.txt", "README.md":
		return true
	default:
		return false
	}
}
