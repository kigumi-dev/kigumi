package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const sourceRecipeFile = ".kigumi-toolchain-build.json"
const maxSourceRecipeBytes = 64 << 10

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
	var recipe struct {
		FormatVersion int      `json:"formatVersion"`
		Tools         []string `json:"tools"`
		Steps         []struct {
			Tool string            `json:"tool"`
			Args []string          `json:"args"`
			Cwd  string            `json:"cwd"`
			Env  map[string]string `json:"env"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(data, &recipe); err != nil {
		return fmt.Errorf("source recipe: %w", err)
	}
	if recipe.FormatVersion != 1 {
		return fmt.Errorf("unsupported source recipe formatVersion %d", recipe.FormatVersion)
	}
	if len(recipe.Tools) == 0 || len(recipe.Tools) > 16 || len(recipe.Steps) == 0 || len(recipe.Steps) > 32 {
		return fmt.Errorf("source recipe requires 1..16 tools and 1..32 steps")
	}
	tools := map[string]bool{}
	for _, tool := range recipe.Tools {
		if tool == "" || tools[tool] {
			return fmt.Errorf("source recipe has an empty or duplicate tool")
		}
		tools[tool] = true
	}
	for _, step := range recipe.Steps {
		if !tools[step.Tool] || step.Args == nil {
			return fmt.Errorf("source recipe step requires a listed tool and args array")
		}
	}
	return nil
}
