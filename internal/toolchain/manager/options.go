package manager

import (
	"errors"
	"fmt"
	"path/filepath"
)

// Options carries the process facts manager reads, so the package never
// consults cwd, PATH, home or environment variables itself.
type Options struct {
	Cwd      string
	Home     string
	Env      []string
	LookPath func(string) (string, error)
}

func (o Options) getenv(name string) string {
	prefix := name + "="
	for i := len(o.Env) - 1; i >= 0; i-- {
		if value, ok := cutEnv(o.Env[i], prefix); ok {
			return value
		}
	}
	return ""
}

func cutEnv(entry, prefix string) (string, bool) {
	if len(entry) < len(prefix) || entry[:len(prefix)] != prefix {
		return "", false
	}
	return entry[len(prefix):], true
}

func (o Options) abs(p string) (string, error) {
	if filepath.IsAbs(p) {
		return filepath.Clean(p), nil
	}
	if o.Cwd == "" {
		return "", errors.New("manager Options.Cwd is required to resolve " + p)
	}
	return filepath.Join(o.Cwd, p), nil
}

func (o Options) lookPath(name string) (string, error) {
	if o.LookPath == nil {
		return "", fmt.Errorf("%s: no process lookup configured", name)
	}
	return o.LookPath(name)
}

func (o Options) storeRoot() (string, error) {
	if v := o.getenv("KIGUMI_TOOLCHAIN_HOME"); v != "" {
		return v, nil
	}
	if xdg := o.getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "kigumi", "toolchains"), nil
	}
	if o.Home == "" {
		return "", errors.New("resolve toolchain store: home directory is unavailable")
	}
	return filepath.Join(o.Home, ".local", "share", "kigumi", "toolchains"), nil
}
