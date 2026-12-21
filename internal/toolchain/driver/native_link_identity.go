package driver

import (
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
	"kigumi/internal/toolchain/native/pkgconfig"
)

func (m *Module) nativeLinkIdentity(library, framework string, t buildconfig.Target) (link.LinkIdentity, bool) {
	value := m.nativeLibrarySearch()
	value.Name, value.Framework = library, framework
	return link.ResolveLinkIdentity(m.compiler, value, t)
}

func (m *Module) nativeLibrarySearch() link.Library {
	var value link.Library
	for _, l := range m.Links {
		if l.Search != "" {
			value.SearchPaths = append(value.SearchPaths, l.Search)
		}
		if l.FrameworkSearch != "" {
			value.FrameworkPaths = append(value.FrameworkPaths, l.FrameworkSearch)
		}
	}
	for _, input := range m.NativeInputs {
		if input.Config != "" && input.Kind == "native" {
			flags, _ := pkgconfig.Flags(input.LDFlags, true)
			value.SearchPaths = append(value.SearchPaths, flags.Search...)
			value.FrameworkPaths = append(value.FrameworkPaths, flags.FrameworkSearch...)
		}
	}
	for _, input := range m.NativeInputs {
		if input.Config != "" && input.Kind == "native" {
			flags, _ := pkgconfig.Flags(input.CFlags, false)
			value.FrameworkPaths = append(value.FrameworkPaths, flags.FrameworkSearch...)
		}
		if input.Kind == "native" && input.Sysroot != "" {
			value.Sysroot = input.Sysroot
		}
	}
	return value
}
