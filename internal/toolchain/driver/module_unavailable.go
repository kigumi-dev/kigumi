package driver

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"kigumi/internal/base/platform"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

// offTarget returns the help for a member that only files filtered out for this target declare.
// The files are parsed on the first lookup, so a build that never misses a member pays nothing.
func (m *Module) offTarget(pkgPath string, skipped []string) func(string) string {
	if len(skipped) == 0 {
		return nil
	}
	var once sync.Once
	declared := map[string][]string{}
	return func(name string) string {
		once.Do(func() {
			for _, abs := range skipped {
				src, ok := m.overlayAt(abs)
				if !ok {
					b, err := os.ReadFile(abs)
					if err != nil {
						continue
					}
					src = b
				}
				tree := syntax.Parse(token.NewFile(filepath.Base(abs), src))
				where := platformTag(filepath.Base(abs))
				for _, n := range sem.DeclaredNames(tree) {
					declared[n] = append(declared[n], where)
				}
			}
		})
		where := declared[name]
		if len(where) == 0 {
			return ""
		}
		return m.unavailableHelp(path.Base(pkgPath)+"."+name, where)
	}
}

func platformTag(file string) string {
	os, arch, _ := platform.Parse(file)
	switch os {
	case "bare":
		return "targets without an operating system"
	case "hosted":
		return "targets with an operating system"
	}
	return strings.Trim(os+"/"+arch, "/")
}

func (m *Module) unavailableHelp(what string, where []string) string {
	where = slices.Compact(slices.Sorted(slices.Values(where)))
	if m.target.Sys == "none" && !m.target.Freestanding() {
		return fmt.Sprintf("`%s` is not available with `--sys none`; declared only for %s", what, strings.Join(where, ", "))
	}
	return fmt.Sprintf("`%s` is not available on target %s; declared only for %s", what, m.target.Name(), strings.Join(where, ", "))
}

// noteOffTarget records a package that exists only for other targets.
func (m *Module) noteOffTarget(pkgPath string, skipped []string) {
	if len(skipped) == 0 {
		return
	}
	var where []string
	for _, abs := range skipped {
		where = append(where, platformTag(filepath.Base(abs)))
	}
	if m.offTargetPkgs == nil {
		m.offTargetPkgs = map[string]string{}
	}
	m.offTargetPkgs[pkgPath] = m.unavailableHelp(pkgPath, where)
}
