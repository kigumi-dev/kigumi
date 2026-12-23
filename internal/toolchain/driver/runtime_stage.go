package driver

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"

	"kigumi/internal/backend/llgen"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/rtcache"
)

var errNoRuntimeCache = errors.New("no cache directory for the runtime")

func (m *Module) runtimeCache() (rtcache.Dir, bool) {
	root, err := m.compiler.CacheRoot()
	if err != nil {
		return "", false
	}
	return rtcache.Open(root), true
}

func runtimeSourceKey(files []llgen.RuntimeFile) string {
	parts := make([]string, 0, 2*len(files))
	for _, f := range files {
		parts = append(parts, f.Name, f.Src)
	}
	return rtcache.Key(parts...)
}

// stageRuntime writes the runtime sources and returns the directory holding them. A hosted, non-reproducible build
// uses a content-addressed directory under the cache so zig's own cache, which keys on the source path, hits across builds.
// A mobile build rewrites rt_float.zig in place and a reproducible or archive build must not share, so those use tmp.
func stageRuntime(m *Module, t buildconfig.Target, tmp string, opts BuildOptions) (string, error) {
	files := append(llgen.RuntimeFiles(t.Sys, t.OS), llgen.RuntimeZigFiles()...)
	if cache, ok := m.runtimeCache(); ok && !t.Archive() && !t.MobileHosted() && !opts.pinCompDir {
		dir, err := cache.Publish("src", runtimeSourceKey(files), func(stage string) error { return writeRuntimeFiles(stage, files) })
		if err == nil && runtimeMatches(dir, files) {
			return dir, nil
		}
	}
	return tmp, writeRuntimeFiles(tmp, files)
}

func runtimeMatches(dir string, files []llgen.RuntimeFile) bool {
	for _, f := range files {
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Name)))
		if err != nil || !bytes.Equal(got, []byte(f.Src)) {
			return false
		}
	}
	return true
}

func writeRuntimeFiles(dir string, files []llgen.RuntimeFile) error {
	for _, f := range files {
		path := filepath.Join(dir, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(f.Src), 0o644); err != nil {
			return err
		}
	}
	return nil
}
