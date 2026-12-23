package driver

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"kigumi/internal/backend/llgen"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
	"kigumi/internal/toolchain/native/rtcache"
	zigtool "kigumi/internal/toolchain/zig"
)

// perOpRuntime reports a build whose module defines rt_std_id over per-op runtime functions, so section GC can prune them.
// --size-min and the other targets keep the runtime's one switch, which measured smaller; reproducible builds keep it to stay isolated.
func perOpRuntime(t buildconfig.Target, opts BuildOptions) bool {
	return t.OS == "linux" && sectionGC(t) && !opts.SizeMin && !t.MobileHosted() && !t.Freestanding() && !t.Device() && t.PlatformAvailable() &&
		!opts.pinCompDir && opts.ccEnv == nil
}

// cachesRuntime adds what only the compiler and flags know: a zig cc and flags that mean the same from any directory.
func cachesRuntime(t buildconfig.Target, cc, cflags []string, opts BuildOptions) bool {
	return perOpRuntime(t, opts) && link.IsZig(cc) && plainCFlags(cflags)
}

// plainCFlags admits only flags that mean the same from any working directory.
func plainCFlags(flags []string) bool {
	for _, f := range flags {
		if !strings.HasPrefix(f, "-D") && !strings.HasPrefix(f, "-U") && !strings.HasPrefix(f, "-fsanitize") && !strings.HasPrefix(f, "-W") && !strings.HasPrefix(f, "-O") {
			return false
		}
	}
	return true
}

// runtimeObjects returns one object per runtime C unit, compiled once per flag set from the sources in srcDir.
// The units are compiled by relative path, so no build directory reaches an object.
func runtimeObjects(m *Module, cc, flags []string, srcDir string, files []llgen.RuntimeFile) ([]string, error) {
	cache, ok := m.runtimeCache()
	if !ok {
		return nil, errNoRuntimeCache
	}
	ident, err := zigIdentity(cc[0])
	if err != nil {
		return nil, err
	}
	var units []string
	for _, f := range files {
		if strings.HasSuffix(f.Name, ".c") {
			units = append(units, f.Name)
		}
	}
	dir, err := cache.Publish("obj", runtimeObjectKey(ident, cc, flags, files), func(stage string) error {
		var wg sync.WaitGroup
		fail := make([]error, len(units))
		for i, u := range units {
			wg.Add(1)
			go func() {
				defer wg.Done()
				args := append(append([]string{}, flags...), "-c", u, "-o", filepath.Join(stage, strings.TrimSuffix(u, ".c")+".o"))
				cmd := exec.Command(cc[0], args...)
				cmd.Dir = srcDir
				var out bytes.Buffer
				cmd.Stderr, cmd.Stdout = &out, &out
				if err := cmd.Run(); err != nil {
					fail[i] = fmt.Errorf("compile the runtime %s: %w\n%s", u, err, out.String())
				}
			}()
		}
		wg.Wait()
		return errors.Join(fail...)
	})
	if err != nil {
		return nil, err
	}
	objs := make([]string, len(units))
	for i, u := range units {
		objs[i] = filepath.Join(dir, strings.TrimSuffix(u, ".c")+".o")
	}
	return objs, nil
}

func runtimeObjectKey(zig string, cc, flags []string, files []llgen.RuntimeFile) string {
	return rtcache.Key(zig, strings.Join(cc, "\x01"), strings.Join(flags, "\x01"), runtimeSourceKey(files))
}

// zigIdentity names a zig build by size, mtime and version, so a replaced binary cannot reuse an object.
func zigIdentity(zig string) (string, error) {
	fp, err := zigtool.Fingerprint(zig)
	if err != nil {
		return "", err
	}
	ver, err := zigtool.Version(zig)
	if err != nil {
		return "", err
	}
	return fp + "\x00" + ver, nil
}
