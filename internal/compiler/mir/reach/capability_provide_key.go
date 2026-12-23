package reach

import "fmt"

// ProvisionKey names the part of p that Provides reads; POSIX hosted OSes share one key
// because no rule or reason text tells them apart, except mobile, where process spawning differs.
func (p Platform) ProvisionKey() string {
	os := p.OS
	if !p.Bare && !p.NoLibc && PosixSignalOS(os) && os != "android" && os != "ios" {
		os = "posix"
	}
	return fmt.Sprintf("%s|%t|%t|%q|%t|%q", os, p.Bare, p.NoLibc, p.Allocator, p.RecoverableOnly, p.ThreadProfile)
}
