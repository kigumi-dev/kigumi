package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const sourceRecipeFile = ".kigumi-toolchain-build.json"
const maxSourceRecipeBytes = 64 << 10

var (
	sourceToolPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	sourceEnvPattern   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	sourceVarPattern   = regexp.MustCompile(`\$\{([^}]*)\}`)
	sourceRecipeVars   = map[string]bool{"source": true, "work": true, "cache": true, "output": true, "os": true, "arch": true}
	sourceProtectedEnv = map[string]bool{
		"GOTOOLCHAIN": true, "GOCACHE": true, "GOMODCACHE": true, "GOPATH": true,
		"GOTMPDIR": true, "GOWORK": true, "GOENV": true, "GOFLAGS": true,
		"GOOS": true, "GOARCH": true, "PATH": true,
	}
)

func sourceJSONValue(raw json.RawMessage, what string) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fmt.Errorf("source recipe %s must not be null", what)
	}
	return nil
}

func sourceObject(raw json.RawMessage, what string) (map[string]json.RawMessage, error) {
	if err := sourceJSONValue(raw, what); err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, fmt.Errorf("source recipe %s must be an object", what)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

func sourceString(raw json.RawMessage, what string) (string, error) {
	if err := sourceJSONValue(raw, what); err != nil {
		return "", err
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("source recipe %s must be a string", what)
	}
	return s, nil
}

func sourceArray(raw json.RawMessage, what string) ([]json.RawMessage, error) {
	if err := sourceJSONValue(raw, what); err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, fmt.Errorf("source recipe %s must be an array", what)
	}
	var values []json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, err
	}
	return values, nil
}

func sourceStrings(raw json.RawMessage, what string) ([]string, error) {
	values, err := sourceArray(raw, what)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(values))
	for i, value := range values {
		s, err := sourceString(value, fmt.Sprintf("%s[%d]", what, i))
		if err != nil {
			return nil, err
		}
		out[i] = s
	}
	return out, nil
}

func checkSourceTemplate(value, what string) error {
	if strings.IndexByte(value, 0) >= 0 {
		return fmt.Errorf("source recipe %s contains a NUL byte", what)
	}
	for _, match := range sourceVarPattern.FindAllStringSubmatch(value, -1) {
		if !sourceRecipeVars[match[1]] {
			return fmt.Errorf("source recipe %s uses unknown variable %q", what, match[0])
		}
	}
	return nil
}

func checkSourceRecipe(root string) error {
	if _, err := sourceGit(root, "ls-files", "--error-unmatch", "--", sourceRecipeFile); err != nil {
		return fmt.Errorf("source build requires a tracked %s: %w", sourceRecipeFile, err)
	}
	name := filepath.Join(root, sourceRecipeFile)
	info, err := os.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file", sourceRecipeFile)
	}
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSourceRecipeBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxSourceRecipeBytes {
		return fmt.Errorf("source recipe exceeds %d bytes", maxSourceRecipeBytes)
	}
	var decoded json.RawMessage
	if err := json.Unmarshal(data, &decoded); err != nil {
		return fmt.Errorf("source recipe: %w", err)
	}
	recipe, err := sourceObject(decoded, "root")
	if err != nil {
		return err
	}
	versionRaw, ok := recipe["formatVersion"]
	if !ok {
		return fmt.Errorf("source recipe: missing formatVersion")
	}
	if err := sourceJSONValue(versionRaw, "formatVersion"); err != nil {
		return err
	}
	var formatVersion int
	if err := json.Unmarshal(versionRaw, &formatVersion); err != nil {
		return fmt.Errorf("source recipe: formatVersion must be an integer")
	}
	if formatVersion != 1 {
		return fmt.Errorf("unsupported source recipe formatVersion %d", formatVersion)
	}
	toolsRaw, ok := recipe["tools"]
	if !ok {
		return fmt.Errorf("source recipe: missing tools")
	}
	toolList, err := sourceStrings(toolsRaw, "tools")
	if err != nil {
		return err
	}
	stepsRaw, ok := recipe["steps"]
	if !ok {
		return fmt.Errorf("source recipe: missing steps")
	}
	stepList, err := sourceArray(stepsRaw, "steps")
	if err != nil {
		return err
	}
	if len(toolList) == 0 || len(toolList) > 16 || len(stepList) == 0 || len(stepList) > 32 {
		return fmt.Errorf("source recipe requires 1..16 tools and 1..32 steps")
	}
	tools := map[string]bool{}
	for _, tool := range toolList {
		if !sourceToolPattern.MatchString(tool) || tools[tool] {
			return fmt.Errorf("source recipe has an invalid or duplicate tool %q", tool)
		}
		tools[tool] = true
	}
	for i, stepRaw := range stepList {
		step, err := sourceObject(stepRaw, fmt.Sprintf("steps[%d]", i))
		if err != nil {
			return err
		}
		toolRaw, ok := step["tool"]
		if !ok {
			return fmt.Errorf("source recipe steps[%d] requires tool", i)
		}
		tool, err := sourceString(toolRaw, fmt.Sprintf("steps[%d].tool", i))
		if err != nil {
			return err
		}
		if !tools[tool] {
			return fmt.Errorf("source recipe step requires a listed tool")
		}
		argsRaw, ok := step["args"]
		if !ok {
			return fmt.Errorf("source recipe steps[%d] requires args", i)
		}
		args, err := sourceStrings(argsRaw, fmt.Sprintf("steps[%d].args", i))
		if err != nil {
			return err
		}
		if len(args) > 256 {
			return fmt.Errorf("source recipe step args exceed 256 strings")
		}
		for j, arg := range args {
			if err := checkSourceTemplate(arg, fmt.Sprintf("steps[%d].args[%d]", i, j)); err != nil {
				return err
			}
		}
		if cwdRaw, ok := step["cwd"]; ok {
			cwd, err := sourceString(cwdRaw, fmt.Sprintf("steps[%d].cwd", i))
			if err != nil {
				return err
			}
			if err := checkSourceTemplate(cwd, fmt.Sprintf("steps[%d].cwd", i)); err != nil {
				return err
			}
		}
		if envRaw, ok := step["env"]; ok {
			env, err := sourceObject(envRaw, fmt.Sprintf("steps[%d].env", i))
			if err != nil {
				return err
			}
			for name, valueRaw := range env {
				if !sourceEnvPattern.MatchString(name) || sourceProtectedEnv[strings.ToUpper(name)] {
					return fmt.Errorf("source recipe environment variable %q is reserved or invalid", name)
				}
				value, err := sourceString(valueRaw, fmt.Sprintf("steps[%d].env.%s", i, name))
				if err != nil {
					return err
				}
				if err := checkSourceTemplate(value, fmt.Sprintf("steps[%d].env.%s", i, name)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
