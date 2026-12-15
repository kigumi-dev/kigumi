package driver

import "kigumi/internal/base/platform"

// `--sys none` asks for no OS services, so it selects the `bare` files like
// a freestanding OS.
func (m *Module) platformFile(name string) (tagged, matches bool) {
	if bits, ok := platform.LongTag(name); ok {
		return true, platform.LongBits(m.target.OS, m.target.Arch) == bits
	}
	if unsigned, ok := platform.CharTag(name); ok {
		return true, platform.CharUnsigned(m.target.OS, m.target.Arch) == unsigned
	}
	os := m.target.OS
	if m.target.Sys == "none" {
		os = "freestanding"
	}
	if platform.Small(name) {
		return true, m.sizeMin
	}
	return platform.File(name, os, m.target.Arch)
}
