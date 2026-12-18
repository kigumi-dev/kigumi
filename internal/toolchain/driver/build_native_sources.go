package driver

import (
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
)

func (m *Module) compileNativeSources(compiler buildconfig.CompilerOptions, dir string, cflags []string, opts BuildOptions, stderr io.Writer) ([]string, error) {
	compiled := map[string]string{}
	for i, input := range m.NativeInputs {
		if !systemSource(input.Kind) {
			continue
		}
		flags, err := m.systemSourceFlags(input, cflags, opts)
		if err != nil {
			return nil, err
		}
		output := filepath.Join(dir, fmt.Sprintf("native%d.o", i))
		args := input.Toolchain.LanguageFlags(input.Kind)
		args = append(args, flags...)
		if opts.pinCompDir {
			args = append(args, link.PrefixMapFlag(compiler)...)
		}
		path, err := compiler.Abs(input.Path)
		if err != nil {
			return nil, err
		}
		args = append(args, "-c", path, "-o", output)
		cmd := exec.Command(input.Toolchain.Program, args...)
		cmd.Dir, cmd.Stderr = dir, stderr
		cmd.Env = link.SourceEnvironment(compiler, dir)
		for _, variable := range opts.ccEnv {
			if strings.HasPrefix(variable, "SOURCE_DATE_EPOCH=") {
				cmd.Env = append(cmd.Env, variable)
			}
		}
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("compile %s with system %s: %w", input.Path, input.Toolchain.Family, err)
		}
		compiled[input.Path] = output
	}
	inputs := make([]string, 0, len(m.Sources))
	for _, path := range m.Sources {
		if object, ok := compiled[path]; ok {
			path = object
		}
		inputs = append(inputs, path)
	}
	return inputs, nil
}
