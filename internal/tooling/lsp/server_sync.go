package lsp

import (
	"context"
	"path/filepath"

	"go.lsp.dev/protocol"

	"kigumi/internal/toolchain/module"
)

// Initialized analyzes the whole workspace so every file gets diagnostics
// before it is opened.
func (s *Server) Initialized(ctx context.Context, _ *protocol.InitializedParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.analyzeWorkspace(ctx)
	return nil
}

// DidChangeWatchedFiles re-analyzes only the modules a changed path
// belongs to or depends on, not the whole workspace.
func (s *Server) DidChangeWatchedFiles(ctx context.Context, p *protocol.DidChangeWatchedFilesParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	roots := map[string]bool{}
	for _, c := range p.Changes {
		path := uriToPath(c.URI)
		if module.IsManifest(filepath.Base(path)) {
			s.publish(ctx, c.URI, s.manifestDiagnostics(c.URI))
		}
		for _, root := range s.invalidateFile(path) {
			roots[root] = true
		}
	}
	s.publishWorkspace(ctx)
	for root := range roots {
		s.analyzeModule(ctx, root, "", true)
	}
	return nil
}

func (s *Server) analyzeWorkspace(ctx context.Context) {
	s.publishWorkspace(ctx)
	for _, root := range s.allModuleRoots() {
		if ctx.Err() != nil {
			return
		}
		s.analyzeModule(ctx, root, "", false)
	}
}

func (s *Server) DidOpen(ctx context.Context, p *protocol.DidOpenTextDocumentParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.docs[p.TextDocument.URI] = p.TextDocument.Text
	s.docVersions[p.TextDocument.URI] = p.TextDocument.Version
	s.analyze(ctx, p.TextDocument.URI)
	return nil
}

func (s *Server) DidChange(ctx context.Context, p *protocol.DidChangeTextDocumentParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := p.TextDocument.URI
	s.docVersions[u] = p.TextDocument.Version
	for _, change := range p.ContentChanges {
		switch c := change.(type) {
		case *protocol.TextDocumentContentChangeWholeDocument:
			s.docs[u] = c.Text
		case *protocol.TextDocumentContentChangePartial:
			text := s.docs[u]
			f := fileOfText(text)
			start, end := offset(f, c.Range.Start), offset(f, c.Range.End)
			s.docs[u] = text[:start] + c.Text + text[end:]
		}
	}
	s.afterEdit(ctx, u)
	return nil
}

func (s *Server) DidClose(ctx context.Context, p *protocol.DidCloseTextDocumentParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.docs, p.TextDocument.URI)
	delete(s.docVersions, p.TextDocument.URI)
	s.shiftMu.Lock()
	delete(s.shifts, p.TextDocument.URI)
	s.shiftMu.Unlock()
	s.analyze(ctx, p.TextDocument.URI)
	return nil
}
