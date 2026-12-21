package audit

import (
	"io/fs"
	"os"
	"path/filepath"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/fixture"
	"kigumi/internal/lang/token"
)

// FixtureCounts tallies the corpus by kind, plus Kigumi `test "..." { }`
// blocks found in .kg sources (std, examples, testdata).
type FixtureCounts struct {
	ByKind     map[string]int `json:"byKind"`
	Total      int            `json:"total"`
	TestBlocks int            `json:"testBlocks"`
}

// CountFixtures scans the manifest's testdata kinds and every .kg file
// under repoRoot for `test "..."` blocks.
func CountFixtures(repoRoot string) (FixtureCounts, error) {
	fc := FixtureCounts{ByKind: map[string]int{}}
	for _, kind := range fixture.Kinds {
		files, err := fixture.Corpus(repoRoot, kind)
		if err != nil {
			return fc, err
		}
		fc.ByKind[kind] = len(files)
		fc.Total += len(files)
	}
	n, err := countTestBlocks(repoRoot)
	if err != nil {
		return fc, err
	}
	fc.TestBlocks = n
	return fc, nil
}

func countTestBlocks(repoRoot string) (int, error) {
	n := 0
	err := filepath.WalkDir(repoRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == "docs" || d.Name() == "docs-new" || d.Name() == ".work" {
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Ext(p) != ".kg" {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		tree := syntax.Parse(token.NewFile(p, src))
		for v := range tree.All() {
			if v.Kind() == syntax.TestDecl {
				n++
			}
		}
		return nil
	})
	return n, err
}
