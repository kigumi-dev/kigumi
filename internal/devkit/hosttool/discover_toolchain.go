package hosttool

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"kigumi/internal/toolchain/zig/store"
)

// Lookup finds an executable by name; the caller supplies the search.
type Lookup func(name string) (string, error)

// Toolchain records which C compilers this host has for native builds: the
// managed store's zig, and an explicit KIGUMI_CC binary. PATH is never searched.
type Toolchain struct {
	Zig   bool `json:"zig"`
	Clang bool `json:"clang"`
}

// DiscoverToolchain mirrors internal/toolchain/driver's C compiler choice without importing it.
// KIGUMI_TEST_NO_CC is the hermetic CI job's gate: it must see the no-toolchain path even when
// the store holds zig or KIGUMI_CC is set.
func DiscoverToolchain(home string) Toolchain {
	if os.Getenv("KIGUMI_TEST_NO_CC") != "" {
		return Toolchain{}
	}
	_, zig := ManagedZig(home)
	return Toolchain{Zig: zig, Clang: explicitCC() != ""}
}

// ManagedZig is the store's default-version zig under home; PATH is never searched.
func ManagedZig(home string) (string, bool) {
	root, err := store.Root("", home)
	if err != nil {
		return "", false
	}
	return store.Installed(root, store.DefaultVersion)
}

func explicitCC() string {
	if p := os.Getenv("KIGUMI_CC"); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// CCompiler names and versions the compiler a native build would use: KIGUMI_CC, else the store's zig; ok is false with neither.
func CCompiler(home string) (name, version string, ok bool) {
	if os.Getenv("KIGUMI_TEST_NO_CC") != "" {
		return "", "", false
	}
	if p := explicitCC(); p != "" {
		return filepath.Base(p), runVersion(p, "--version"), true
	}
	if p, found := ManagedZig(home); found {
		return "zig", runVersion(p, "version"), true
	}
	return "", "", false
}

func runVersion(name string, arg string) string {
	out, err := exec.Command(name, arg).Output()
	if err != nil {
		return "unknown"
	}
	line, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(line)
}
