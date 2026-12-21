package release

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/workspace"
)

type candidate struct {
	opts                                                                Options
	plan                                                                *Plan
	repository, output, scratch, repo, source, sourceHash, originalRefs string
	members                                                             []workspace.Member
}

func (c *candidate) prepare() error {
	id, err := module.ParseFullCommitHex(c.opts.Candidate)
	if err != nil {
		return fmt.Errorf("--candidate needs a full commit object ID: %w", err)
	}
	c.repository, err = c.git(c.opts.Repository, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	dirty, err := c.git(c.repository, "status", "--porcelain=v1", "--untracked-files=normal")
	if err != nil {
		return err
	}
	if dirty != "" {
		return fmt.Errorf("release candidate repository has uncommitted changes; commit or remove them before validation")
	}
	kind, err := c.git(c.repository, "cat-file", "-t", id.Hex)
	if err != nil {
		return err
	}
	if kind != "commit" {
		return fmt.Errorf("candidate %s is a %s, not a commit", id.Hex, kind)
	}
	c.originalRefs, err = c.git(c.repository, "show-ref", "--head")
	if err != nil {
		return err
	}
	c.plan.Tree, err = c.git(c.repository, "rev-parse", id.Hex+"^{tree}")
	if err != nil {
		return err
	}
	if err = c.prepareOutput(); err != nil {
		return err
	}
	c.scratch, err = os.MkdirTemp(c.output, ".validation-")
	if err != nil {
		return err
	}
	c.repo = filepath.Join(c.scratch, "repository.git")
	c.source = filepath.Join(c.scratch, "candidate")
	if err = os.MkdirAll(c.source, 0o755); err != nil {
		return err
	}
	if _, err = c.git("", "init", "--quiet", "--bare", "--template=", "--object-format="+id.Algorithm.String(), c.repo); err != nil {
		return err
	}
	if _, err = c.git(c.repo, "fetch", "--quiet", "--no-tags", "--", c.repository, id.Hex+":refs/heads/candidate"); err != nil {
		return err
	}
	if _, err = c.git(c.repo, "--work-tree="+c.source, "checkout", "--quiet", id.Hex, "--", "."); err != nil {
		return err
	}
	c.sourceHash, err = module.TreeHash(c.source)
	if err != nil {
		return err
	}
	file := c.opts.WorkspaceFile
	if file == "" {
		file = workspace.FileName
	}
	if filepath.IsAbs(file) {
		file, err = filepath.Rel(c.repository, file)
		if err != nil {
			return err
		}
	}
	if !contained(c.source, filepath.Join(c.source, file)) {
		return fmt.Errorf("workspace file must be inside the candidate repository")
	}
	c.plan.Workspace = filepath.ToSlash(file)
	data, err := os.ReadFile(filepath.Join(c.source, file))
	if err != nil {
		return err
	}
	f := token.NewFile(file, data)
	manifest, ds := workspace.Parse(f)
	if d, ok := diag.FirstError(ds); ok {
		return fmt.Errorf("%s", diag.RenderAll(f, []diag.Diagnostic{d}))
	}
	c.members, ds = workspace.Members(filepath.Dir(filepath.Join(c.source, file)), manifest, c.opts.Compiler)
	if d, ok := diag.FirstError(ds); ok {
		return fmt.Errorf("%s", diag.RenderAll(f, []diag.Diagnostic{d}))
	}
	if err = c.targets(); err != nil {
		return err
	}
	return c.installTags()
}

func (c *candidate) prepareOutput() error {
	if c.opts.Output == "" {
		return fmt.Errorf("--output is required; choose a new evidence directory outside the candidate repository")
	}
	output, err := c.opts.Compiler.Abs(c.opts.Output)
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(output))
	if err != nil {
		return err
	}
	output = filepath.Join(parent, filepath.Base(output))
	if contained(c.repository, output) {
		return fmt.Errorf("release evidence must be outside the candidate repository")
	}
	if err = os.Mkdir(output, 0o755); err != nil {
		return fmt.Errorf("create new evidence directory: %w", err)
	}
	c.output = output
	return nil
}

func (c *candidate) unchanged() error {
	if c.sourceHash != "" {
		hash, err := module.TreeHash(c.source)
		if err != nil {
			return err
		}
		if hash != c.sourceHash {
			return fmt.Errorf("candidate source changed during validation; discard this plan and validate again")
		}
	}
	refs, err := c.git(c.repository, "show-ref", "--head")
	if err != nil {
		return err
	}
	if refs != c.originalRefs {
		return fmt.Errorf("candidate repository refs changed during validation; validate again")
	}
	return nil
}

func contained(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
