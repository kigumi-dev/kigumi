package module

import (
	"path/filepath"
	"regexp"
	"strings"

	"kigumi/internal/lang/diag"
)

func (s NativeSource) Language() string {
	if s.Kind != "" {
		return s.Kind
	}
	if s.Asm {
		return "asm"
	}
	return "c"
}

var cxxStandard = regexp.MustCompile(`^(c\+\+|gnu\+\+)(98|03|11|14|17|20|23|26)$`)

func nativeSourceOf(r Record) (NativeSource, []diag.Diagnostic) {
	s := NativeSource{Package: r.Fields["package"], When: r.Fields["when"], Compiler: r.Fields["compiler"], CXXStd: r.Fields["cxx_std"], CXXRuntime: r.Fields["cxx_runtime"]}
	var ds []diag.Diagnostic
	bad := func(message, help string) {
		ds = append(ds, diag.Errorf(diag.Location{Span: r.Span}, message).WithHelp(help))
	}
	count := 0
	for _, kind := range []string{"c", "asm", "cxx", "objc", "objcxx"} {
		if path := r.Fields[kind]; path != "" {
			s.Path, s.Kind, count = path, kind, count+1
		}
	}
	if count != 1 {
		bad("Source needs exactly one of `c`, `asm`, `cxx`, `objc` or `objcxx`: a file or a directory relative to the module", `write Source { c: "native" } or Source { cxx: "native", compiler: "g++", cxx_runtime: "libstdc++" }`)
	} else if !insideModule(s.Path) {
		bad("Source paths stay inside the module", `use a source path relative to the module, such as "native/bridge.cpp"`)
	}
	switch s.Kind {
	case "c", "asm":
		if s.Compiler != "" || s.CXXStd != "" || s.CXXRuntime != "" {
			bad("Source compiler and C++ options require cxx, objc or objcxx", `keep Source { c: "native" } unchanged; use cxx for C++ sources`)
		}
		s.Asm, s.Kind = s.Kind == "asm", ""
	case "cxx", "objc", "objcxx":
		if s.Compiler == "" || strings.ContainsAny(s.Compiler, "\x00\n\r") || strings.HasPrefix(s.Compiler, "-") || (!filepath.IsAbs(s.Compiler) && strings.ContainsAny(s.Compiler, "/\\")) {
			bad("Source compiler must name a system compiler on PATH or an absolute executable path", `write compiler: "g++" for C++ or compiler: "clang" for Objective-C`)
		}
		if s.Kind == "objc" {
			if s.CXXStd != "" || s.CXXRuntime != "" {
				bad("Objective-C Source does not take C++ options", "use objcxx for Objective-C++ or omit cxx_std and cxx_runtime")
			}
		} else {
			if s.CXXRuntime != "libstdc++" && s.CXXRuntime != "libc++" {
				bad("C++ Source needs an explicit cxx_runtime", `write cxx_runtime: "libstdc++" or cxx_runtime: "libc++" to match the linked libraries`)
			}
			if s.CXXStd != "" && !cxxStandard.MatchString(s.CXXStd) {
				bad("invalid Source cxx_std", `use a standard such as cxx_std: "c++17" or "gnu++20"`)
			}
		}
	}
	return s, ds
}
