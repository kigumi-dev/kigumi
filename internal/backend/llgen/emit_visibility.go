package llgen

import (
	"regexp"
	"strings"

	"kigumi/internal/compiler/sem"
)

var (
	defineName = regexp.MustCompile(`^define [^@]*@("(?:[^"\\]|\\.)*"|[^\s(]+)\(`)
	globalDef  = regexp.MustCompile(`^@("(?:[^"\\]|\\.)*"|[^\s=]+) = `)
	dataStart  = map[string]bool{"global": true, "constant": true, "unnamed_addr": true, "local_unnamed_addr": true}
)

func isRuntimeHook(name string) bool { return strings.HasPrefix(name, "rt_sys_") }

func (e *emitter) publicSymbols() map[string]bool {
	keep := map[string]bool{"main": true, "kigumi_main": true}
	if e.entrySymbol != "" {
		keep[e.entrySymbol] = true
	}
	for _, f := range e.p.Funcs {
		if e.r.Entity(f.Ent).Kind == sem.EntFn && e.r.Fn(f.Ent).Export != "" {
			keep[e.cName(f.Ent)] = true
		}
	}
	for _, ent := range e.r.StaticEntities() {
		if owner, _ := e.r.StaticOwnerOf(ent); owner == sem.StaticExport {
			keep[e.r.StaticSymbolOf(ent)] = true
		}
	}
	return keep
}

// Hidden, not internal: the C shim and runtime objects of the same archive still name these symbols.
func (e *emitter) hideInternals(ir string) string {
	keep := e.publicSymbols()
	public := func(quoted string) bool {
		name := strings.Trim(quoted, `"`)
		if e.library && isRuntimeHook(name) {
			return false
		}
		return keep[name] || isRuntimeHook(name) || strings.HasPrefix(name, "llvm.")
	}
	lines := strings.Split(ir, "\n")
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "define "):
			rest := strings.TrimPrefix(l, "define ")
			first, _, _ := strings.Cut(rest, " ")
			if linkage[first] {
				continue
			}
			if m := defineName.FindStringSubmatch(l); m != nil && !public(m[1]) {
				lines[i] = "define hidden " + rest
			}
		case strings.HasPrefix(l, "@"):
			m := globalDef.FindStringSubmatch(l)
			if m == nil || public(m[1]) {
				continue
			}
			rest := l[len(m[0]):]
			first, _, _ := strings.Cut(rest, " ")
			if dataStart[first] {
				lines[i] = m[0] + "hidden " + rest
			}
		}
	}
	return strings.Join(lines, "\n")
}

var linkage = map[string]bool{"internal": true, "private": true, "weak": true, "weak_odr": true, "linkonce": true, "linkonce_odr": true, "external": true, "available_externally": true, "common": true, "extern_weak": true, "hidden": true, "protected": true, "dso_local": true}
