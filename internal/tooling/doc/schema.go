package doc

import (
	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/contract/schema"
	"kigumi/internal/toolchain/driver"
)

// SchemaIRJSON renders m's versioned typed Schema IR, stamping the given
// target/profile onto the envelope.
func SchemaIRJSON(m *driver.Module, res *sem.Result, attr, target, profile string) ([]byte, error) {
	mod, _ := schema.Build(m, res, schema.Options{Attr: attr, Target: target, Profile: profile})
	return schema.ProjectJSON(mod)
}
