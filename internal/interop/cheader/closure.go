package cheader

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// DepRunner reports the header's full transitive #include closure; tests
// substitute a fake instead of invoking zig.
type DepRunner func(zigPath, target, headerPath string) ([]string, error)

// RunZigDeps is the default DepRunner: translate-c's own frontend (Aro)
// does not report files read, so this asks `zig cc -M` (clang) instead.
func RunZigDeps(zigPath, target, headerPath string) ([]string, error) {
	return runZigDeps("-M", zigPath, target, headerPath)
}

func RunZigUserDeps(zigPath, target, headerPath string) ([]string, error) {
	return runZigDeps("-MM", zigPath, target, headerPath)
}

func runZigDeps(flag, zigPath, target, headerPath string) ([]string, error) {
	return runZigDepsWithFlags(flag, zigPath, target, headerPath, nil)
}

func runZigDepsWithFlags(flag, zigPath, target, headerPath string, flags []string) ([]string, error) {
	flags = normalizeFlags(flags)
	args := []string{"cc", flag, "-x", "c-header"}
	if target != "" {
		args = append(args, "-target", target)
	}
	args = append(args, flags...)
	args = append(args, headerPath)
	cmd := exec.Command(zigPath, args...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("zig cc %s %s: %w\n%s", flag, headerPath, err, errOut.String())
	}
	return parseMakeDeps(out.String()), nil
}

// parseMakeDeps reads a `cc -M` Makefile rule, dropping its own target and
// decoding the escapes make uses for prerequisite file names.
func parseMakeDeps(out string) []string {
	joined := strings.ReplaceAll(out, "\\\r\n", " ")
	joined = strings.ReplaceAll(joined, "\\\n", " ")
	var deps []string
	for _, line := range strings.Split(joined, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		colon := makeRuleColon(line)
		if colon < 0 {
			continue
		}
		deps = append(deps, parseMakeWords(line[colon+1:])...)
	}
	return deps
}

func makeRuleColon(line string) int {
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			i++
		case '#':
			return -1
		case ':':
			return i
		}
	}
	return -1
}

func parseMakeWords(s string) []string {
	var deps []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			deps = append(deps, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			i++
			switch s[i] {
			case '\r', '\n':
				flush()
			default:
				cur.WriteByte(s[i])
			}
		case c == '$' && i+1 < len(s) && s[i+1] == '$':
			cur.WriteByte('$')
			i++
		case c == '#':
			flush()
			return deps
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			flush()
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return deps
}
