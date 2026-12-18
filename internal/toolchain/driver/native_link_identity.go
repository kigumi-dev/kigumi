package driver

import (
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
)

func (m *Module) nativeLinkIdentity(library, framework string, t buildconfig.Target) (link.LinkIdentity, bool) {
	value := link.Library{Name: library, Framework: framework}
	for _, l := range m.Links {
		if l.Search != "" {
			value.SearchPaths = append(value.SearchPaths, l.Search)
		}
		if l.FrameworkSearch != "" {
			value.FrameworkPaths = append(value.FrameworkPaths, l.FrameworkSearch)
		}
	}
	for _, input := range m.NativeInputs {
		if input.Kind == "native" && input.Sysroot != "" {
			value.Sysroot = input.Sysroot
		}
	}
	return link.ResolveLinkIdentity(m.compiler, value, t)
}
