package config

import (
	"os"

	"kigumi/internal/toolchain/zig"
	"kigumi/internal/toolchain/zig/store"
)

func (o CompilerOptions) ToolLookup() zig.Lookup { return zig.InDirs(o.PathDirs) }

// noCCompilerEnv makes CCompiler report no compiler even when one is on the search path. The
// hermetic CI job sets it so the suite proves it needs no C toolchain instead of silently using
// the runner image's clang.
const noCCompilerEnv = "KIGUMI_TEST_NO_CC"

// ManagedZig is the store's zig at store.DefaultVersion; PATH is never searched.
func (o CompilerOptions) ManagedZig() (string, bool) {
	root, err := o.ZigStoreRoot("")
	if err != nil || root == "" {
		return "", false
	}
	return store.Installed(root, store.DefaultVersion)
}

// CCompiler is the explicit CC, else `zig cc` from ManagedZig, or nil when the store lacks it.
func (o CompilerOptions) CCompiler() []string {
	if len(o.CCompilerArgv) > 0 {
		return append([]string(nil), o.CCompilerArgv...)
	}
	if os.Getenv(noCCompilerEnv) != "" {
		return nil
	}
	if o.CC != "" {
		return []string{o.CC}
	}
	if p, ok := o.ManagedZig(); ok {
		return []string{p, "cc"}
	}
	return nil
}

func (o CompilerOptions) LookTool(name string) (string, error) { return o.ToolLookup()(name) }

// ZigStoreRoot is the managed zig store: override, else under the options' Home; neither is an error.
func (o CompilerOptions) ZigStoreRoot(override string) (string, error) {
	return store.Root(override, o.Home)
}
