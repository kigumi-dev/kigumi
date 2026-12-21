package cheader

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"kigumi/internal/toolchain/zig"
)

// Runner executes `zig translate-c` and returns its stdout; a test can substitute
// a counting fake to check that a cache hit never invokes it.
type Runner func(zigPath, target, headerPath string) ([]byte, error)

// RunZig is the default Runner: `zig translate-c -lc [-target T] header.h`; freestanding
// and UEFI have no libc sysroot, so headers beyond the compiler's built-in set fail here too.
func RunZig(zigPath, target, headerPath string) ([]byte, error) {
	return runZigWithFlags(zigPath, target, headerPath, nil)
}

func normalizeFlags(flags []string) []string {
	var out []string
	for i, flag := range flags {
		if value, ok := strings.CutPrefix(flag, "--sysroot="); ok {
			if out == nil {
				out = append([]string(nil), flags[:i]...)
			}
			out = append(out, "--sysroot", value)
			continue
		}
		if out != nil {
			out = append(out, flag)
		}
	}
	if out == nil {
		return flags
	}
	return out
}

func runZigWithFlags(zigPath, target, headerPath string, flags []string) ([]byte, error) {
	flags = normalizeFlags(flags)
	args := []string{"translate-c", "-lc"}
	if target != "" {
		args = append(args, "-target", target)
	}
	args = append(args, flags...)
	args = append(args, headerPath)
	cmd := exec.Command(zigPath, args...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("zig translate-c %s: %w\n%s", headerPath, err, errOut.String())
	}
	return out.Bytes(), nil
}

// zigVersionString is informational only, unlike zig.Fingerprint: never
// part of the cache key, so a lookup never depends on it succeeding.
func zigVersionString(zigPath string) string {
	v, err := zig.Version(zigPath)
	if err != nil {
		return ""
	}
	return v
}

// translateBoth runs translate-c on header and, for the baseline Generate
// diffs against, on an empty file with the same flags. A signed-char target
// gets a corrected copy of the header first (see charCorrectedHeader).
func translateBoth(run Runner, zigPath, target, header string, abi ABI) (full, baseline string, err error) {
	headerPath, cleanup, err := charCorrectedHeader(header, abi)
	if err != nil {
		return "", "", err
	}
	if cleanup != nil {
		defer cleanup()
	}
	fullOut, err := run(zigPath, target, headerPath)
	if err != nil {
		return "", "", err
	}
	dir, err := os.MkdirTemp("", "kigumi-cheader")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(dir)
	empty := filepath.Join(dir, "empty.h")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		return "", "", err
	}
	baseOut, err := run(zigPath, target, empty)
	if err != nil {
		return "", "", err
	}
	return string(fullOut), string(baseOut), nil
}
