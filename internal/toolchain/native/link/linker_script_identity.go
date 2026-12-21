package link

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func libraryDigest(path, sysroot string) (string, error) {
	active := map[string]bool{}
	var visit func(string) (string, error)
	visit = func(path string) (string, error) {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return "", err
		}
		if active[resolved] {
			return "", fmt.Errorf("library script cycle at %s", path)
		}
		active[resolved] = true
		defer delete(active, resolved)
		data, err := os.ReadFile(resolved)
		if err != nil {
			return "", err
		}
		if bytes.HasPrefix(data, []byte("!<thin>\n")) {
			return "", fmt.Errorf("thin archive has external members")
		}
		script, yes, err := parseLibraryScript(data)
		if err != nil {
			return "", err
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(data))
		if !yes {
			return digest, nil
		}
		h := sha256.New()
		fmt.Fprintln(h, digest)
		for _, input := range script.inputs {
			if filepath.Clean(path) != resolved && !filepath.IsAbs(input) && !strings.HasPrefix(input, "=") && !strings.HasPrefix(input, "$SYSROOT") {
				return "", fmt.Errorf("relative input through a symlinked library script is not supported")
			}
			dependency, err := findScriptInput(resolved, input, sysroot)
			if err != nil {
				return "", err
			}
			content, err := visit(dependency)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(h, "%q %s\n", dependency, content)
		}
		digest = fmt.Sprintf("%x", h.Sum(nil))
		return digest, nil
	}
	return visit(path)
}

func scriptPath(script, path, sysroot string) string {
	if strings.HasPrefix(path, "=") {
		return filepath.Join(sysroot, strings.TrimPrefix(path, "="))
	}
	if strings.HasPrefix(path, "$SYSROOT") {
		return filepath.Join(sysroot, strings.TrimPrefix(path, "$SYSROOT"))
	}
	if filepath.IsAbs(path) {
		if sysroot != "" {
			relative, err := filepath.Rel(sysroot, script)
			if err == nil && filepath.IsLocal(relative) {
				return filepath.Join(sysroot, path)
			}
		}
		return path
	}
	return filepath.Join(filepath.Dir(script), path)
}

func findScriptInput(script, input, sysroot string) (string, error) {
	if strings.HasPrefix(input, "-l") {
		return "", fmt.Errorf("context-dependent library script input %q", input)
	}
	path := scriptPath(script, input, sysroot)
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return path, nil
	}
	return "", fmt.Errorf("unresolved library script input %q", input)
}
