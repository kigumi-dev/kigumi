package link

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	buildconfig "kigumi/internal/toolchain/config"
)

func SourceDependencies(o buildconfig.CompilerOptions, tool *SourceToolchain, kind, path string, flags []string) ([]SourceIdentity, error) {
	args := append(tool.LanguageFlags(kind), flags...)
	output, _, err := sourceQuery(o, tool.Program, append(args, "-M", "-MT", "kigumi_source", path)...)
	if err != nil {
		return nil, err
	}
	paths := sourceMakeDependencies(output)
	if len(paths) == 0 {
		return nil, fmt.Errorf("Source compiler did not report dependencies for %q", path)
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	var inputs []SourceIdentity
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			path, err = o.Abs(path)
			if err != nil {
				return nil, err
			}
		}
		identity, err := sourceIdentity(path)
		if err != nil {
			return nil, fmt.Errorf("Source dependency %q: %w", path, err)
		}
		inputs = append(inputs, identity)
	}
	return inputs, nil
}

func sourceMakeDependencies(out string) []string {
	joined := strings.ReplaceAll(out, "\\\n", " ")
	_, rhs, ok := strings.Cut(joined, ":")
	if !ok {
		return nil
	}
	var deps []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			deps = append(deps, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(rhs); i++ {
		switch c := rhs[i]; {
		case c == '\\' && i+1 < len(rhs):
			cur.WriteByte(rhs[i+1])
			i++
		case c == '$' && i+1 < len(rhs) && rhs[i+1] == '$':
			cur.WriteByte('$')
			i++
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			flush()
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return deps
}
