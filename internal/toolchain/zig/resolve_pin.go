package zig

import (
	"fmt"

	"kigumi/internal/toolchain/zig/store"
)

// Resolved is one module's fully-resolved zig: the path to use, where it
// came from, and whether it satisfies the module's pin.
type Resolved struct {
	Path   string
	Source string // "managed store" or "$KIGUMI_ZIG"
	Check
}

// ForModule resolves zig from kigumi's own sources only, never PATH:
// explicit (KIGUMI_ZIG, version-checked against the pin or store.DefaultVersion) first, then the managed
// store's exact version (the pin, else store.DefaultVersion). Path is "" when neither
// has it; the caller may then fetch into the store.
func ForModule(storeRoot, explicit, want string) Resolved {
	if want == "" {
		want = store.DefaultVersion
	}
	if explicit != "" {
		c := CheckZig(explicit, want)
		return Resolved{Path: c.Path, Source: "$KIGUMI_ZIG", Check: c}
	}
	if storeRoot != "" {
		if path, ok := store.Installed(storeRoot, want); ok {
			return Resolved{Path: path, Source: "managed store", Check: Check{Path: path, Version: want, Want: want}}
		}
	}
	return Resolved{Source: "managed store", Check: Check{Want: want, Err: fmt.Errorf("no managed zig %s in the store", want)}}
}
