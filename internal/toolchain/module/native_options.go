package module

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"kigumi/internal/base/platform"
	"kigumi/internal/lang/diag"
)

type NativeOptions struct {
	Package, When, Sysroot, Config string
	Include, Define                []string
	CFlags, LDFlags                []string
}

var manifestLists = map[string][]string{
	"Native": {"include", "define", "cflags", "ldflags"},
	"Header": {"include", "define"},
}

func nativeOptionsOf(r Record) NativeOptions {
	return NativeOptions{Package: r.Fields["package"], When: r.Fields["when"], Sysroot: r.Fields["sysroot"], Config: r.Fields["config"], Include: r.StringLists["include"], Define: r.StringLists["define"], CFlags: r.StringLists["cflags"], LDFlags: r.StringLists["ldflags"]}
}

func nativeWhenDiags(r Record) []diag.Diagnostic {
	when := r.Fields["when"]
	if when == "" || platform.ValidCondition(when) {
		return nil
	}
	return []diag.Diagnostic{diag.Errorf(diag.Location{Span: r.Span}, fmt.Sprintf("invalid native target condition %q", when)).WithHelp(`use a platform suffix such as "linux", "darwin", "amd64", "linux_arm64", "hosted" or "bare"`)}
}

func nativePath(p string) bool {
	return p != "" && !strings.ContainsRune(p, 0) && (filepath.IsAbs(p) || insideModule(p))
}

func nativeOptionsDiags(r Record) []diag.Diagnostic {
	var ds []diag.Diagnostic
	bad := func(message, help string) {
		ds = append(ds, diag.Errorf(diag.Location{Span: r.Span}, message).WithHelp(help))
	}
	if config := r.Fields["config"]; config != "" && (!insideModule(config) || strings.ContainsRune(config, 0)) {
		bad("native config must be a file inside the module", `write config: "native/gtk.json" after running kigumi mod pkg-config --output native/gtk.json gtk4`)
	}
	paths := append([]string{}, r.StringLists["include"]...)
	if sysroot := r.Fields["sysroot"]; sysroot != "" {
		paths = append(paths, sysroot)
	}
	for _, dir := range paths {
		if !nativePath(dir) {
			bad("native include and sysroot paths must be absolute or stay inside the module", `use "include" for a module directory or an explicit absolute SDK directory`)
		}
	}
	for _, define := range r.StringLists["define"] {
		name, _, _ := strings.Cut(define, "=")
		if !validCSymbol.MatchString(name) || strings.ContainsRune(define, 0) {
			bad(fmt.Sprintf("invalid native define %q", define), `write a C identifier or an assignment such as "FEATURE=1"`)
		}
	}
	for _, field := range []string{"cflags", "ldflags"} {
		for _, arg := range r.StringLists[field] {
			if !ValidNativeFlag(arg) {
				bad(fmt.Sprintf("%s argument %q is not a supported standalone compiler option", field, arg), "use include, define, sysroot, Link search, frameworkSearch and rpath for native paths; only non-file compiler options are supported, each as one string")
			}
		}
	}
	return ds
}

var nativeValueFlag = regexp.MustCompile(`^(-std=(c|gnu|c\+\+|gnu\+\+)[0-9]+|-mmacosx-version-min=[0-9]+(\.[0-9]+)*|-fvisibility=(default|hidden|internal|protected)|-O[0123sz]|-W(no-)?[A-Za-z][A-Za-z0-9-]*(=[A-Za-z0-9-]+)?)$`)

// ValidNativeFlag accepts standalone options with no untracked file inputs.
func ValidNativeFlag(arg string) bool {
	switch arg {
	case "-msse", "-msse2", "-mfpmath=sse", "-mms-bitfields", "-fblocks", "-fno-blocks", "-fPIC", "-fpic", "-fPIE", "-fpie", "-pthread", "-fexceptions", "-fno-exceptions", "-frtti", "-fno-rtti", "-fno-omit-frame-pointer", "-ffunction-sections", "-fdata-sections", "-g", "-g0", "-rdynamic", "-Wl,--export-dynamic", "-Wl,--as-needed", "-Wl,--no-as-needed", "-Wl,--gc-sections", "-Wl,-dead_strip", "-Wl,-headerpad_max_install_names", "-Wl,-z,defs", "-Wl,-z,relro", "-Wl,-z,now":
		return true
	}
	return nativeValueFlag.MatchString(arg)
}

func linkDiags(r Record) []diag.Diagnostic {
	lib, framework := r.Fields["library"], r.Fields["framework"]
	fail := func(message, help string) []diag.Diagnostic {
		return []diag.Diagnostic{diag.Errorf(diag.Location{Span: r.Span}, message).WithHelp(help)}
	}
	if lib != "" && framework != "" {
		return fail("Link cannot combine a library and a framework", "write separate Link records for the library and framework")
	}
	if lib == "" && framework == "" && r.Fields["search"] == "" && r.Fields["frameworkSearch"] == "" && r.Fields["rpath"] == "" {
		return fail("Link needs a library, framework, search path or rpath", `write Link { library: "m", when: "linux" }`)
	}
	for _, name := range []string{lib, framework} {
		if strings.ContainsAny(name, "/\\\x00") || strings.HasPrefix(name, "-") {
			return fail("Link library and framework must be names, not paths", `use library: "foo" with search: "native/lib"`)
		}
	}
	for _, field := range []string{"search", "frameworkSearch"} {
		if p := r.Fields[field]; p != "" && !nativePath(p) {
			return fail("Link "+field+" must be absolute or stay inside the module", `use "native/lib" or an explicit absolute SDK directory`)
		}
	}
	if strings.ContainsAny(r.Fields["rpath"], "\x00\n\r") {
		return fail("Link rpath contains a control character", `use a runtime path such as "$ORIGIN/lib"`)
	}
	return nil
}
