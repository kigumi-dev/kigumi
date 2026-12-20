package check

import (
	"kigumi/internal/cli/ops"
	"kigumi/internal/cli/session"
)

func run(io session.IO, opts options) error { return ops.RunCheck(io, opts) }
