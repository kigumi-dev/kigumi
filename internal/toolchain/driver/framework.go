package driver

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
)

// Only tools registered by a framework may run.
type FrameworkDescriptor struct {
	Name, Version string
	Dir           string
	Tools         map[string]ToolProgram
}

type ToolProgram struct {
	Path     string   `json:"program"`
	Args     []string `json:"args,omitempty"`
	Env      []string `json:"-"`
	EnvNames []string `json:"env,omitempty"`
}

// builtinToolchainName is the Framework name ResolveGraph answers for Builder.toolchain from the driver's own linked compiler, not a kigumi.framework.kg.
const builtinToolchainName = "toolchain"

func isBuiltinToolchainTool(name string) bool {
	switch name {
	case "cc", "ld", "lld-link", "objcopy":
		return true
	}
	return false
}

func toolchainDescriptor(o buildconfig.CompilerOptions, cacheDir string) FrameworkDescriptor {
	fd := FrameworkDescriptor{Name: builtinToolchainName, Tools: map[string]ToolProgram{}}
	cc := o.CCompiler()
	if len(cc) == 0 {
		return fd
	}
	isZig := strings.EqualFold(filepath.Base(cc[0]), "zig") || strings.EqualFold(filepath.Base(cc[0]), "zig.exe")
	var env []string
	if isZig && cacheDir != "" {
		env = []string{"ZIG_GLOBAL_CACHE_DIR=" + cacheDir}
	}
	fd.Tools["cc"] = ToolProgram{Path: cc[0], Args: cc[1:], Env: env}
	for name, candidates := range map[string][]string{
		"ld":       {"ld.lld", "ld"},
		"lld-link": {"lld-link"},
		"objcopy":  {"llvm-objcopy", "objcopy"},
	} {
		if isZig {
			command := name
			if name == "ld" {
				command = "ld.lld"
			}
			fd.Tools[name] = ToolProgram{Path: cc[0], Args: []string{command}, Env: env}
			continue
		}
		for _, candidate := range candidates {
			if program, err := o.LookTool(candidate); err == nil {
				fd.Tools[name] = ToolProgram{Path: program}
				break
			}
		}
	}
	return fd
}

var frameworkFields = map[string][]string{
	"Framework": {"name", "version"},
	"Tool":      {"name", "program"},
}

// ParseFrameworkFile parses and validates a kigumi.framework.kg buffer.
func ParseFrameworkFile(f *token.File) (FrameworkDescriptor, []diag.Diagnostic) {
	recs, ds := module.ParseRecordsWithStringLists(f, frameworkFields, map[string][]string{"Tool": {"args", "env"}})
	fd := FrameworkDescriptor{Tools: map[string]ToolProgram{}}
	seenFramework, seenTool := false, map[string]bool{}
	for _, r := range recs {
		switch r.Kind {
		case "Framework":
			if seenFramework {
				ds = append(ds, diag.Errorf(diag.Location{Span: r.Span}, "only one Framework record is allowed per descriptor"))
				continue
			}
			seenFramework = true
			fd.Name, fd.Version = r.Fields["name"], r.Fields["version"]
		case "Tool":
			if r.Fields["program"] == "" {
				ds = append(ds, diag.Errorf(diag.Location{Span: r.Span}, "Tool needs a program"))
			}
			name := r.Fields["name"]
			if seenTool[name] {
				ds = append(ds, diag.Errorf(diag.Location{Span: r.Span}, fmt.Sprintf("tool %q is declared twice in this descriptor", name)))
				continue
			}
			seenTool[name] = true
			env := r.StringLists["env"]
			for _, err := range validateToolEnvNames(env) {
				ds = append(ds, diag.Errorf(diag.Location{Span: r.Span}, err.Error()).WithHelp(`list each non-reserved variable once, for example env: ["PKG_CONFIG_PATH"]`))
			}
			fd.Tools[name] = ToolProgram{Path: r.Fields["program"], Args: r.StringLists["args"], EnvNames: env}
		}
	}
	if fd.Name == "" && len(ds) == 0 {
		ds = append(ds, diag.Errorf(diag.Location{Span: token.Span{}}, "the descriptor needs a Framework record"))
	}
	return fd, ds
}

// LoadFrameworks reads the descriptor of every root that has one.
func LoadFrameworks(roots []string) ([]FrameworkDescriptor, error) {
	var out []FrameworkDescriptor
	for _, dir := range roots {
		src, err := os.ReadFile(filepath.Join(dir, module.FrameworkFileName))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		f := token.NewFile(module.FrameworkFileName, src)
		fd, ds := ParseFrameworkFile(f)
		fd.Dir = dir
		if len(ds) > 0 {
			return nil, fmt.Errorf("%s: %s", filepath.Join(dir, module.FrameworkFileName), diag.RenderAll(f, ds[:1]))
		}
		out = append(out, fd)
	}
	return out, nil
}

// program resolves a registered tool to the ToolProgram to execute; a
// relative Path is taken from the descriptor's own directory.
func (fd FrameworkDescriptor) program(tool string) (ToolProgram, bool) {
	tp, ok := fd.Tools[tool]
	if !ok || filepath.IsAbs(tp.Path) {
		return tp, ok
	}
	tp.Path = filepath.Join(fd.Dir, filepath.FromSlash(tp.Path))
	return tp, true
}
