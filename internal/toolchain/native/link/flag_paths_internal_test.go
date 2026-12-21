package link

import (
	"path/filepath"
	"reflect"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
)

func TestResolveFlagPaths(t *testing.T) {
	cwd := t.TempDir()
	o := buildconfig.CompilerOptions{Cwd: cwd}
	abs := func(p string) string { return filepath.Join(cwd, p) }
	in := []string{"-Iinc", "-I", "inc2", "-Llib", "-L", "lib2", "-isystem", "sys", "-Tscript.ld", "-T", "s2.ld", "extra.c", "obj.o", "libx.a", "link.ld", "-lm", "-DX=1", "-Wl,--gc-sections", "-I/abs", "/abs/y.c"}
	want := []string{"-I" + abs("inc"), "-I", abs("inc2"), "-L" + abs("lib"), "-L", abs("lib2"), "-isystem", abs("sys"), "-T" + abs("script.ld"), "-T", abs("s2.ld"), abs("extra.c"), abs("obj.o"), abs("libx.a"), abs("link.ld"), "-lm", "-DX=1", "-Wl,--gc-sections", "-I/abs", "/abs/y.c"}
	got, err := ResolveFlagPaths(o, in)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ResolveFlagPaths = %q, %v\nwant %q", got, err, want)
	}
	if _, err := ResolveFlagPaths(buildconfig.CompilerOptions{}, []string{"-Iinc"}); err == nil {
		t.Error("a relative path with an empty Cwd must fail")
	}
	if got, err := ResolveFlagPaths(buildconfig.CompilerOptions{}, []string{"-O2", "-I/abs"}); err != nil || len(got) != 2 {
		t.Errorf("flags without relative paths need no Cwd: %q %v", got, err)
	}
}

func TestResolveFlagPathForms(t *testing.T) {
	cwd := t.TempDir()
	o := buildconfig.CompilerOptions{Cwd: cwd}
	abs := func(p string) string { return filepath.Join(cwd, p) }
	cases := []struct{ in, want []string }{
		{[]string{"-iquote", "q"}, []string{"-iquote", abs("q")}},
		{[]string{"-iquoteq"}, []string{"-iquote" + abs("q")}},
		{[]string{"-idirafter", "d", "-idirafter", "/d"}, []string{"-idirafter", abs("d"), "-idirafter", "/d"}},
		{[]string{"-include", "pre.h"}, []string{"-include", abs("pre.h")}},
		{[]string{"-includepre.h"}, []string{"-include" + abs("pre.h")}},
		{[]string{"-include-pchpre.h.pch"}, []string{"-include-pchpre.h.pch"}},
		{[]string{"-include=pre.h"}, []string{"-include=pre.h"}},
		{[]string{"--sysroot=sr"}, []string{"--sysroot=" + abs("sr")}},
		{[]string{"--sysroot", "sr"}, []string{"--sysroot", abs("sr")}},
		{[]string{"--sysroot=/sr"}, []string{"--sysroot=/sr"}},
		{[]string{"-Wl,-T,s.ld"}, []string{"-Wl,-T," + abs("s.ld")}},
		{[]string{"-Wl,-rpath,lib"}, []string{"-Wl,-rpath,lib"}},
		{[]string{"-Wl,-rpath,$ORIGIN/lib"}, []string{"-Wl,-rpath,$ORIGIN/lib"}},
		{[]string{"-Wl,-rpath-link,lib"}, []string{"-Wl,-rpath-link," + abs("lib")}},
		{[]string{"-Xlinker", "-rpath", "-Xlinker", "$ORIGIN/../lib"}, []string{"-Xlinker", "-rpath", "-Xlinker", "$ORIGIN/../lib"}},
		{[]string{"-Xlinker", "-rpath", "-Xlinker", "a/b"}, []string{"-Xlinker", "-rpath", "-Xlinker", "a/b"}},
		{[]string{"-Xlinker", "-T", "-O2", "-Xlinker", "x"}, []string{"-Xlinker", "-T", "-O2", "-Xlinker", "x"}},
		{[]string{"-Xlinker", "--script=s.ld"}, []string{"-Xlinker", "--script=" + abs("s.ld")}},
		{[]string{"-isystem=foo", "-I=foo"}, []string{"-isystem=foo", "-I=foo"}},
		{[]string{"-Wl,-rpath,/lib"}, []string{"-Wl,-rpath,/lib"}},
		{[]string{"-Wl,--script=s.ld,--gc-sections"}, []string{"-Wl,--script=" + abs("s.ld") + ",--gc-sections"}},
		{[]string{"-Wl,--gc-sections", "-Wl,-z,noexecstack"}, []string{"-Wl,--gc-sections", "-Wl,-z,noexecstack"}},
		{[]string{"-Wl,-T", "-Wl,s.ld"}, []string{"-Wl,-T", "-Wl," + abs("s.ld")}},
		{[]string{"-Wl,-T", "-O2", "-Wl,s.ld"}, []string{"-Wl,-T", "-O2", "-Wl,s.ld"}},
		{[]string{"-Xlinker", "-T", "-Xlinker", "s.ld"}, []string{"-Xlinker", "-T", "-Xlinker", abs("s.ld")}},
		{[]string{"-Xlinker", "-rpath-link", "-Xlinker", "lib"}, []string{"-Xlinker", "-rpath-link", "-Xlinker", abs("lib")}},
		{[]string{"-Xlinker", "sub/x.map"}, []string{"-Xlinker", abs("sub/x.map")}},
		{[]string{"-Xlinker", "--gc-sections", "-Xlinker", "-z", "-Xlinker", "noexecstack"}, []string{"-Xlinker", "--gc-sections", "-Xlinker", "-z", "-Xlinker", "noexecstack"}},
		{[]string{"-Ttext=0x1000", "-Tdata=0x2000"}, []string{"-Ttext=0x1000", "-Tdata=0x2000"}},
		{[]string{"@args.rsp", "@/abs.rsp"}, []string{"@" + abs("args.rsp"), "@/abs.rsp"}},
		{[]string{"-O2", "-lm", "-DX=1", "-std=c11"}, []string{"-O2", "-lm", "-DX=1", "-std=c11"}},
	}
	for _, c := range cases {
		got, err := ResolveFlagPaths(o, c.in)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("ResolveFlagPaths(%q) = %q, %v\nwant %q", c.in, got, err, c.want)
		}
	}
}

func TestResolveFlagPathAdditionalLinkerForms(t *testing.T) {
	cwd := t.TempDir()
	o := buildconfig.CompilerOptions{Cwd: cwd}
	abs := func(p string) string { return filepath.Join(cwd, p) }
	cases := []struct{ in, want []string }{
		{[]string{"-imacros", "macro.h"}, []string{"-imacros", abs("macro.h")}},
		{[]string{"-imacrosmacro.h"}, []string{"-imacros" + abs("macro.h")}},
		{[]string{"-Wl,-Llib"}, []string{"-Wl,-L" + abs("lib")}},
		{[]string{"-Wl,--library-path=lib"}, []string{"-Wl,--library-path=" + abs("lib")}},
		{[]string{"-Wl,--library-path,lib"}, []string{"-Wl,--library-path," + abs("lib")}},
		{[]string{"-Wl,--library-path", "-Wl,lib"}, []string{"-Wl,--library-path", "-Wl," + abs("lib")}},
		{[]string{"-Wl,-Ts.ld"}, []string{"-Wl,-T" + abs("s.ld")}},
		{[]string{"-Wl,--script", "s.ld"}, []string{"-Wl,--script", abs("s.ld")}},
		{[]string{"-Wl,--script=s.ld"}, []string{"-Wl,--script=" + abs("s.ld")}},
		{[]string{"-Wl,--version-script=vers.map"}, []string{"-Wl,--version-script=" + abs("vers.map")}},
		{[]string{"-Wl,--version-script,vers.map"}, []string{"-Wl,--version-script," + abs("vers.map")}},
		{[]string{"-Wl,--version-script", "-Wl,vers.map"}, []string{"-Wl,--version-script", "-Wl," + abs("vers.map")}},
		{[]string{"-Wl,--version-script=vers.map,--gc-sections"}, []string{"-Wl,--version-script=" + abs("vers.map") + ",--gc-sections"}},
		{[]string{"-Wl,-Llib,--version-script,vers.map"}, []string{"-Wl,-L" + abs("lib") + ",--version-script," + abs("vers.map")}},
		{[]string{"--version-script", "vers.map"}, []string{"--version-script", abs("vers.map")}},
		{[]string{"--version-script=vers.map"}, []string{"--version-script=" + abs("vers.map")}},
		{[]string{"--script", "s.ld"}, []string{"--script", abs("s.ld")}},
		{[]string{"--script=s.ld"}, []string{"--script=" + abs("s.ld")}},
		{[]string{"-Xlinker", "-Llib"}, []string{"-Xlinker", "-L" + abs("lib")}},
		{[]string{"-Xlinker", "-Ts.ld"}, []string{"-Xlinker", "-T" + abs("s.ld")}},
		{[]string{"-Xlinker", "--version-script=v.map"}, []string{"-Xlinker", "--version-script=" + abs("v.map")}},
		{[]string{"-Xlinker", "--version-script", "-Xlinker", "v.map"}, []string{"-Xlinker", "--version-script", "-Xlinker", abs("v.map")}},
		{[]string{"-Xlinker", "--version-script=v.map,--gc-sections"}, []string{"-Xlinker", "--version-script=" + abs("v.map") + ",--gc-sections"}},
		{[]string{"mod.S", "lib.so", "obj.obj", "foo.lib"}, []string{abs("mod.S"), abs("lib.so"), abs("obj.obj"), abs("foo.lib")}},
		// Runtime paths and option arguments that are not build inputs stay put.
		{[]string{"-Wl,-rpath,libfoo.so"}, []string{"-Wl,-rpath,libfoo.so"}},
		{[]string{"-Wl,-soname,libfoo.so"}, []string{"-Wl,-soname,libfoo.so"}},
		{[]string{"-Wl,-Ttext=0x1000"}, []string{"-Wl,-Ttext=0x1000"}},
		{[]string{"-Wl,-L=lib"}, []string{"-Wl,-L=lib"}},
		{[]string{"-Xlinker", "-soname", "-Xlinker", "libfoo.so"}, []string{"-Xlinker", "-soname", "-Xlinker", "libfoo.so"}},
		{[]string{"-Xlinker", "-L=lib"}, []string{"-Xlinker", "-L=lib"}},
		{[]string{"-Xlinker", "-rpath", "-Xlinker", "foo.so"}, []string{"-Xlinker", "-rpath", "-Xlinker", "foo.so"}},
		{[]string{"-Xlinker", "-Ttext=0x1000"}, []string{"-Xlinker", "-Ttext=0x1000"}},
	}
	for _, c := range cases {
		got, err := ResolveFlagPaths(o, c.in)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("ResolveFlagPaths(%q) = %q, %v\nwant %q", c.in, got, err, c.want)
		}
	}
}
