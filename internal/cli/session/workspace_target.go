package session

import (
	"fmt"
	"path/filepath"
	"strings"

	"kigumi/internal/toolchain/workspace"
)

func (s Session) WorkspaceTarget(target string) (Session, string, error) {
	if s.WorkspaceFile == "" {
		return s, target, nil
	}
	ctx, err := s.WorkspaceContext(s.WorkspaceFile)
	if err != nil {
		return s, "", err
	}
	target, err = s.WorkspaceTargetPath(ctx, target)
	if err != nil {
		return s, "", err
	}
	s.Workspace, err = ctx.ResolveForBuild(CompilerOptions())
	return s, target, err
}

// WorkspaceTargetPath validates the member and target against ctx without
// resolving the shared lock, so callers can reject bad selections before a
// get writes.
func (s Session) WorkspaceTargetPath(ctx *workspace.ResolutionContext, target string) (string, error) {
	member, err := ctx.MemberPath(s.WorkspaceMember)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(member.Directory, target)
	}
	target, err = filepath.EvalSymlinks(target)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(member.Directory, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("workspace target must be inside member %s; pass an entry relative to that member", member.Path)
	}
	root, _, script, err := resolveTarget(target)
	if err != nil {
		return "", err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil || script || root != member.Directory {
		return "", fmt.Errorf("workspace target must belong to member %s; select that member's module or entry", member.Path)
	}
	return target, nil
}

// FilePrefix names the workspace member holding root, so its files stay
// distinguishable from another member's in diagnostics and baselines.
func (s Session) FilePrefix(root string) string {
	if s.Workspace == nil {
		return ""
	}
	member, err := s.Workspace.MemberRoot(root)
	if err != nil {
		return ""
	}
	return member.Path
}
