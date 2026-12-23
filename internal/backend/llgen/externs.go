package llgen

import (
	"slices"

	"kigumi/internal/backend/llgen/ir"
)

// externs is rendered from runtimeFns (runtime_decls.go) so the two never
// drift apart. A module that defines rt_std_id itself drops its declaration.
var (
	externs       = ir.RenderExterns(runtimeFns)
	externsOwnStd = ir.RenderExterns(slices.DeleteFunc(slices.Clone(runtimeFns), func(f RuntimeFn) bool { return f.Name == rtStdId.Name }))
)
