package manager

import (
	"fmt"
	"io"
	"strings"
	"sync/atomic"

	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/version"
)

var noticePending atomic.Bool

// TakeNotice reports and clears whether MaybeReexec already emitted a toolchain warning in this process.
func TakeNotice() bool { return noticePending.Swap(false) }

func resetNotice() { noticePending.Store(false) }

func warnf(stderr io.Writer, format string, args ...any) {
	noticePending.Store(true)
	if stderr == nil {
		return
	}
	fmt.Fprint(stderr, diag.WarningLine(fmt.Sprintf(format, args...)))
}

// MismatchWarning describes a manifest toolchain requirement the running compiler does not satisfy.
func MismatchWarning(tc module.Toolchain, p version.Provenance) (string, bool) {
	if currentSatisfies(tc, p) {
		return "", false
	}
	need := tc.Kigumi.Version
	if src := tc.Kigumi.Source; src != nil {
		switch {
		case src.Commit != "":
			need += " (source commit " + src.Commit + ")"
		case src.Tag != "":
			need += " (source tag " + src.Tag + ")"
		}
	}
	return fmt.Sprintf("this module needs kigumi %s; this toolchain is %s; run `kigumi toolchain update` or `kigumi toolchain switch` to select a matching toolchain", need, compilerIdentity(p)), true
}

func currentBelowMinimum(constraint, release string) bool {
	if constraint == "" {
		return false
	}
	rng, err := module.ParseVersionRange(constraint)
	if err != nil {
		return false
	}
	tag, err := module.ParseVersionTag("v" + strings.TrimPrefix(release, "v"))
	if err != nil {
		return false
	}
	return rng.BelowMinimum(tag.Version)
}
