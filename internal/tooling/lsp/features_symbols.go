package lsp

import (
	"context"
	"slices"
	"sort"
	"strings"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func (s *Server) DocumentSymbol(ctx context.Context, p *protocol.DocumentSymbolParams) (protocol.DocumentSymbolResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	text, ok := s.docs[p.TextDocument.URI]
	if !ok {
		return nil, nil
	}
	if cached, ok := s.docSyms[p.TextDocument.URI]; ok && cached.text == text {
		if s.hierarchicalSymbols {
			return cached.syms, nil
		}
		return flattenDocumentSymbols(p.TextDocument.URI, cached.syms), nil
	}
	syms := documentSymbols(syntax.Parse(token.NewFile(uriToPath(p.TextDocument.URI), []byte(text))))
	s.docSyms[p.TextDocument.URI] = docSymbols{text, syms}
	if s.hierarchicalSymbols {
		return syms, nil
	}
	return flattenDocumentSymbols(p.TextDocument.URI, syms), nil
}

func flattenDocumentSymbols(u uri.URI, syms protocol.DocumentSymbolSlice) protocol.SymbolInformationSlice {
	out := protocol.SymbolInformationSlice{}
	var add func(sym protocol.DocumentSymbol, container *string)
	add = func(sym protocol.DocumentSymbol, container *string) {
		out = append(out, protocol.SymbolInformation{
			BaseSymbolInformation: protocol.BaseSymbolInformation{Name: sym.Name, Kind: sym.Kind, ContainerName: container},
			Location:              protocol.Location{URI: u, Range: sym.Range},
		})
		for _, child := range sym.Children {
			name := sym.Name
			add(child, &name)
		}
	}
	for _, sym := range syms {
		add(sym, nil)
	}
	return out
}

var keywords = []string{"fn", "let", "mut", "pub", "type", "interface", "const", "import", "from", "match", "if", "else", "for", "in",
	"return", "fail", "defer", "break", "continue", "is", "pure", "noalloc", "unsafe", "async", "await", "comptime",
	"allocator", "asm", "extern", "export", "test", "resource", "move", "self", "static", "true", "false", "None", "Some", "Ok", "Err"}

// Completion offers keywords, names in scope, then import candidates; a bare name wins over a same-named import.
func (s *Server) Completion(ctx context.Context, p *protocol.CompletionParams) (protocol.CompletionResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if items, ok := s.memberCompletion(ctx, p.TextDocumentPositionParams); ok {
		return items, nil
	}
	seen := map[string]bool{}
	items := protocol.CompletionItemSlice{}
	add := func(label string, kind protocol.CompletionItemKind, detail string) {
		if seen[label] {
			return
		}
		seen[label] = true
		item := protocol.CompletionItem{Label: label, Kind: kind}
		if detail != "" {
			item.Detail = protocol.NewOptional(detail)
		}
		items = append(items, item)
	}
	for _, k := range keywords {
		add(k, protocol.CompletionItemKindKeyword, "")
	}
	snap := s.loadDocFresh(ctx, p.TextDocument.URI)
	// Scope items are already deduped by the checker; a file it could not
	// see falls back to raw package declarations, then plain identifiers.
	if snap.res != nil {
		for _, sc := range s.scopeItems(snap, p.TextDocumentPositionParams) {
			if !seen[sc.Label] {
				seen[sc.Label] = true
				items = append(items, sc)
			}
		}
	} else {
		if snap.mod != nil {
			path := snap.packageOf(uriToPath(p.TextDocument.URI))
			if pkg := snap.mod.Packages[path]; pkg != nil {
				for _, t := range pkg.Files {
					for d := range t.List(t.Root).IDs() {
						name, kind, _, ok := declSymbol(t, d)
						if !ok || strings.Contains(name, ".") {
							continue
						}
						add(name, completionKind(kind), path)
					}
				}
			}
		}
		if text, ok := s.docs[p.TextDocument.URI]; ok {
			t := syntax.Parse(token.NewFile("", []byte(text)))
			for _, tok := range t.Toks {
				if tok.Kind == token.Ident {
					add(tok.Text(t.File.Src), protocol.CompletionItemKindVariable, "")
				}
			}
		}
	}
	// Auto-import candidates run last, so a local declaration or scope
	// binding is never shadowed by a same-named import suggestion.
	if snap.mod != nil {
		for _, item := range s.autoImportItems(snap, p.TextDocument.URI) {
			if !seen[item.Label] {
				seen[item.Label] = true
				items = append(items, item)
			}
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Label < items[j].Label })
	return items, nil
}

// declRange covers the declaration and its name token; a node span omits
// token slots, so a bodiless `pub type Arena` would end before its name.
func declRange(t *syntax.Tree, d syntax.NodeID, nameTok uint32) protocol.Range {
	eof := slices.IndexFunc(t.Toks, func(tk token.Token) bool { return tk.Kind == token.EOF })
	if eof < 0 {
		eof = len(t.Toks)
	}
	return declRangeAt(t, d, nameTok, eof)
}

func declRangeAt(t *syntax.Tree, d syntax.NodeID, nameTok uint32, eof int) protocol.Range {
	sp, name := t.Span(d), t.Toks[nameTok].Span
	sp.Start, sp.End = min(sp.Start, name.Start), max(sp.End, name.End)
	sp.End = closeBracesAt(t, sp, eof)
	return spanRange(t.File, sp)
}

// closeBraces extends the end of sp over the closing braces its tokens leave open, which a node span can stop short of.
func closeBraces(t *syntax.Tree, sp token.Span) token.Pos {
	eof := slices.IndexFunc(t.Toks, func(tk token.Token) bool { return tk.Kind == token.EOF })
	if eof < 0 {
		eof = len(t.Toks)
	}
	return closeBracesAt(t, sp, eof)
}

func closeBracesAt(t *syntax.Tree, sp token.Span, eof int) token.Pos {
	depth := 0
	end := sp.End
	toks := t.Toks[:eof]
	first := sort.Search(len(toks), func(i int) bool { return toks[i].Start >= sp.Start })
	for _, tk := range toks[first:] {
		if tk.Start >= sp.End && depth <= 0 {
			break
		}
		switch tk.Kind {
		case token.LBrace:
			depth++
		case token.RBrace:
			depth--
			end = max(end, tk.Span.End)
		}
	}
	return end
}
