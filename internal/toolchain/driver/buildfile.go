package driver

import (
	"fmt"

	"kigumi/internal/compiler/syntax"
	buildconfig "kigumi/internal/toolchain/config"
)

// BuildFileName is the build program at a module root: ordinary Kigumi
// source with a single `fn configure(b: build.Builder) -> Void!`.
const BuildFileName = "build.kg"

// ReadBuildFile parses root/build.kg; ok is false when there is none.
func ReadBuildFile(root string) (*syntax.Tree, bool, error) {
	t, ok, err := parseBuildFile(root, nil, buildconfig.CompilerOptions{}, BuildFileName)
	if err != nil || !ok {
		return nil, ok, err
	}
	if t.HasErrors() {
		return t, true, fmt.Errorf("%s:\n%s", BuildFileName, diagRender(t))
	}
	return t, true, nil
}

// ParsedBuildFile is a build.kg tree passed from a CLI parse to LoadBuildProgramParsed without parsing the file again.
type ParsedBuildFile struct {
	tree *syntax.Tree
}

// ParseBuildFile parses root/build.kg once for a later LoadBuildProgramParsed call; ok is false when there is none.
func ParseBuildFile(root string) (*ParsedBuildFile, bool, error) {
	tree, ok, err := ReadBuildFile(root)
	if err != nil || !ok {
		return nil, ok, err
	}
	return &ParsedBuildFile{tree: tree}, true, nil
}

// LoadBuildProgramParsed loads root's module and checks an already parsed build.kg.
func LoadBuildProgramParsed(root string, file *ParsedBuildFile, opts LoadOptions) (*BuildProgram, bool, error) {
	root, err := resolveModuleRoot(opts.Compiler, root)
	if err != nil {
		return nil, false, nil
	}
	if file == nil || file.tree == nil {
		return nil, true, fmt.Errorf("no parsed %s to load", BuildFileName)
	}
	return loadBuildProgramTree(root, file.tree, opts)
}
