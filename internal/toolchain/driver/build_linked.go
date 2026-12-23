package driver

import (
	"io"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
)

// linked is a compiled module and the C library its build links.
type linked struct {
	m              *Module
	code           compiled
	t              buildconfig.Target
	link           Linkage
	cc             []string
	cflags, lflags []string
}

// compileLinked compiles m and resolves its linkage, reloading m when its Header records were translated for another C
// library; with emit and no Header record the IR cannot depend on the linkage, so it is only checked without installing zig.
func compileLinked(m *Module, stderr io.Writer, opts BuildOptions, emit bool) (linked, bool, error) {
	t := opts.Target
	if t.OS == "" {
		t = m.compiler.HostOrAmbient()
	}
	eo := emitOptionsFor(t)
	eo.PerOp = perOpRuntime(t, opts)
	code, ok, err := compile(m, stderr, t, eo, opts.Root, opts.Decl)
	if err != nil || !ok {
		return linked{code: code}, ok, err
	}
	nativeC, nativeLD, err := m.nativeFlags()
	if err != nil {
		return linked{}, false, err
	}
	cflags := append(append([]string{}, nativeC...), opts.CFlags...)
	cflags = withCompilerSysroot(m.compiler, t, cflags)
	lflags := append(append([]string{}, nativeLD...), opts.LinkFlags...)
	l := linked{m: m, code: withRuntimeABI(t, code, cflags), t: t}
	if l.cflags, err = link.ResolveFlagPaths(m.compiler, cflags); err != nil {
		return l, false, err
	}
	if l.lflags, err = link.ResolveFlagPaths(m.compiler, lflags); err != nil {
		return l, false, err
	}
	if emit && len(m.headers.triples) == 0 {
		cc, err := CCompilerFor(m)
		if err != nil {
			return l, false, err
		}
		l.t, l.link, err = resolveLinkage(m, t, opts.Link, len(cc) == 0 || link.IsZig(cc), l.code, l.cflags, l.lflags)
		return l, err == nil, err
	}
	if err := checkLinkedRuntimeABI(m, l.cflags, l.lflags, l.code.Abi); err != nil {
		return l, false, err
	}
	if l.cc, err = CCompilerFor(m); err != nil {
		return l, false, err
	}
	if l.cc == nil {
		return l, false, noCCompilerError(m)
	}
	if l.t, l.link, err = resolveLinkage(m, t, opts.Link, link.IsZig(l.cc), l.code, l.cflags, l.lflags); err != nil {
		return l, false, err
	}
	if m.headers.match(l.t) {
		if err := m.finishSystemSources(l.cflags, l.t, opts); err != nil {
			return l, false, err
		}
		return l, true, nil
	}
	r, err := reloadForHeaders(m, l.t)
	if err != nil {
		return l, false, err
	}
	l, ok, err = compileLinked(r, stderr, opts, emit)
	m.lastAnalysis = r.lastAnalysis
	return l, ok, err
}
