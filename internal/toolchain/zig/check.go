package zig

import (
	"fmt"
	"os"
)

// Check is one resolution attempt: the zig found (if any), the
// version it reports when Want is pinned, and whether that matched.
type Check struct {
	// Path is "" when no usable zig was found at all.
	Path string
	// Version is "" unless Want is pinned and the resolved zig answered
	// `zig version`.
	Version string
	// Want is the pinned version Check was asked to verify; "" means unpinned.
	Want string
	// Mismatch is set when Want is pinned and Version differs from it.
	Mismatch bool
	// Err is the resolution or `zig version` failure; set only when Want is
	// pinned, or an explicit override was given and failed to resolve.
	Err error
}

// CheckZig verifies the explicit zig binary (KIGUMI_ZIG): it must exist and,
// report exactly want, probed with a timeout so a blocking binary cannot hang the compiler.
func CheckZig(explicit, want string) Check {
	c := Check{Path: explicit, Want: want}
	if st, err := os.Stat(explicit); err != nil {
		return Check{Want: want, Err: fmt.Errorf("KIGUMI_ZIG=%s: %w", explicit, err)}
	} else if st.IsDir() {
		return Check{Want: want, Err: fmt.Errorf("KIGUMI_ZIG=%s is a directory, not the zig binary", explicit)}
	}
	v, err := Version(explicit)
	if err != nil {
		c.Err = err
		return c
	}
	c.Version = v
	c.Mismatch = v != want
	return c
}
