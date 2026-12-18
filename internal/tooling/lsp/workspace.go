package lsp

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/workspace"
)

type editorWorkspace struct {
	file     string
	noLocal  bool
	dirty    bool
	context  *workspace.ResolutionContext
	resolved *workspace.Resolved
	err      error
	unsaved  bool
	lastMode string
	declared map[string]bool
}

func (s *Server) configureWorkspace(file string, noLocal bool) error {
	if file == "" {
		return nil
	}
	if !filepath.IsAbs(file) {
		root := s.primaryRoot()
		if root == "" {
			return fmt.Errorf("workspaceFile must be absolute when the editor has no workspace folder")
		}
		file = filepath.Join(root, file)
	}
	s.dependencyWorkspace = &editorWorkspace{file: filepath.Clean(file), noLocal: noLocal || os.Getenv("KIGUMI_LOCAL") == "off", dirty: true}
	return nil
}

func (s *Server) workspaceMode() string {
	if w := s.dependencyWorkspace; w != nil {
		return "workspace " + w.file
	}
	return "module"
}

func (s *Server) openOverlay() map[string][]byte {
	overlay := make(map[string][]byte, len(s.docs))
	for u, text := range s.docs {
		if u.IsFile() {
			overlay[uriToPath(u)] = []byte(text)
		}
	}
	return overlay
}

func (w *editorWorkspace) refresh(o buildconfig.CompilerOptions, overlay map[string][]byte) {
	if !w.dirty {
		return
	}
	w.dirty = false
	w.resolved = nil
	w.declared = w.declaredMembers(overlay)
	next, err := workspace.ReadOverlay(w.file, workspace.Options{NoLocal: w.noLocal}, overlay)
	if err == nil {
		w.context = next
		w.resolved, err = next.ResolveForBuild(o)
	}
	w.unsaved = false
	for path, data := range overlay {
		if !w.configurationFile(path) {
			continue
		}
		saved, readErr := os.ReadFile(path)
		if readErr != nil || !bytes.Equal(saved, data) {
			w.unsaved = true
			break
		}
	}
	if err != nil && w.unsaved {
		err = fmt.Errorf("unsaved workspace settings: %w; save or undo the editor changes before running `kigumi workspace get`", err)
	}
	w.err = err
}

func (w *editorWorkspace) memberRoots() map[string]bool {
	roots := map[string]bool{}
	for root := range w.declared {
		roots[root] = true
	}
	if w.context != nil {
		for _, member := range w.context.Members {
			roots[member.Directory] = true
		}
	}
	return roots
}

func (s *Server) workspaceFor(root string, overlay map[string][]byte) (*workspace.Resolved, error) {
	w := s.dependencyWorkspace
	if w == nil {
		return nil, nil
	}
	w.refresh(s.compiler, overlay)
	if w.memberRoots()[root] || w.context == nil && pathWithin(filepath.Dir(w.file), root) {
		return w.resolved, w.err
	}
	return nil, nil
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func (w *editorWorkspace) configurationFile(path string) bool {
	if !pathWithin(filepath.Dir(w.file), path) {
		return false
	}
	if path == w.file || path == filepath.Join(filepath.Dir(w.file), workspace.LockName) {
		return true
	}
	name := filepath.Base(path)
	if w.context == nil || w.err != nil {
		return name == module.ManifestName || name == module.LocalName
	}
	if path == filepath.Join(w.context.Root, module.LocalName) {
		return true
	}
	for _, member := range w.context.Members {
		if name == module.ManifestName && path == filepath.Join(member.Directory, name) {
			return true
		}
		if name == module.LocalName && pathWithin(filepath.Dir(path), member.Directory) {
			return true
		}
	}
	return false
}

func (s *Server) invalidateWorkspace(path string) map[string]bool {
	w := s.dependencyWorkspace
	if w == nil || !w.configurationFile(path) {
		return nil
	}
	roots := w.memberRoots()
	w.dirty = true
	w.refresh(s.compiler, s.openOverlay())
	for root := range w.memberRoots() {
		roots[root] = true
	}
	if len(roots) == 0 {
		for root := range s.states {
			if pathWithin(filepath.Dir(w.file), root) {
				roots[root] = true
			}
		}
	}
	return roots
}

func (s *Server) publishWorkspace(ctx context.Context) {
	w := s.dependencyWorkspace
	if w == nil {
		return
	}
	w.refresh(s.compiler, s.openOverlay())
	mode := s.workspaceMode()
	if w.unsaved {
		mode += " (unsaved editor settings)"
	}
	if mode != w.lastMode {
		s.logf(ctx, protocol.MessageTypeLog, "dependency mode: %s", mode)
		w.lastMode = mode
	}
	var ds []protocol.Diagnostic
	if w.err != nil {
		ds = []protocol.Diagnostic{{Message: protocol.String(w.err.Error()), Severity: protocol.DiagnosticSeverityError}}
	}
	s.publish(ctx, uri.File(w.file), ds)
}
