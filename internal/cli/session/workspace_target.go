package session

import (
	"fmt"
	"path/filepath"
	"strings"
)

func (s Session) WorkspaceTarget(target string) (Session, string, error) {
	if s.WorkspaceFile == "" {
		return s, target, nil
	}
	ctx, err := s.WorkspaceContext(s.WorkspaceFile)
	if err != nil {
		return s, "", err
	}
	member, err := ctx.MemberPath(s.WorkspaceMember)
	if err != nil {
		return s, "", err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(member.Directory, target)
	}
	target, err = filepath.EvalSymlinks(target)
	if err != nil {
		return s, "", err
	}
	rel, err := filepath.Rel(member.Directory, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return s, "", fmt.Errorf("workspace target must be inside member %s; pass an entry relative to that member", member.Path)
	}
	root, _, script, err := resolveTarget(target)
	if err != nil {
		return s, "", err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil || script || root != member.Directory {
		return s, "", fmt.Errorf("workspace target must belong to member %s; select that member's module or entry", member.Path)
	}
	s.Workspace, err = ctx.ResolveForBuild(CompilerOptions())
	return s, target, err
}
