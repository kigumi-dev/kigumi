package driver

func (m *Module) nativeLinkFlags() []string {
	var flags []string
	for _, l := range m.Links {
		if l.Search != "" {
			search := l.Search
			if abs, err := m.compiler.Abs(search); err == nil {
				search = abs
			}
			flags = append(flags, "-L"+search)
		}
		if l.FrameworkSearch != "" {
			flags = append(flags, "-F"+l.FrameworkSearch)
		}
		if l.Framework != "" {
			flags = append(flags, "-framework", l.Framework)
		}
		if l.Rpath != "" {
			flags = append(flags, "-Xlinker", "-rpath", "-Xlinker", l.Rpath)
		}
		if l.Library != "" {
			flags = append(flags, "-l"+l.Library)
		}
	}
	return flags
}
