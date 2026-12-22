package config

import (
	"maps"
	"slices"
	"testing"

	"kigumi/internal/lang/target"
)

// The console OS list the other packages read and the device table name the same OSes.
func TestDeviceTableMatchesConsoleOSes(t *testing.T) {
	if got, want := slices.Sorted(maps.Keys(devices)), slices.Sorted(slices.Values(target.ConsoleOSes)); !slices.Equal(got, want) {
		t.Errorf("device table %v, console OSes %v", got, want)
	}
	for os, d := range devices {
		if target.ForArch(os, d.arch).Arch != d.arch {
			t.Errorf("%s: arch %s has no layout", os, d.arch)
		}
	}
}

func TestDeviceDigestFollowsTable(t *testing.T) {
	a := Target{OS: "psp"}.DeviceDigest()
	d := devices["psp"]
	d.flags = append(slices.Clone(d.flags), "-DX")
	devices["psp"] = d
	defer func() { d.flags = d.flags[:len(d.flags)-1]; devices["psp"] = d }()
	if a == (Target{OS: "psp"}).DeviceDigest() {
		t.Error("a flag edit must change the digest")
	}
}
