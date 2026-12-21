package ops

import (
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/manager"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/version"
)

func warnToolchain(io session.IO, tc module.Toolchain) {
	msg, ok := manager.MismatchWarning(tc, version.Current())
	if !ok || manager.TakeNotice() {
		return
	}
	exit.PrintWarning(io.Err, msg)
}
