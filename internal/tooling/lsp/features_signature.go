package lsp

import (
	"context"
	"strings"

	"go.lsp.dev/protocol"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

// SignatureHelp shows the callee's signature while the arguments of a
// call are being typed, with the parameter under the cursor active.
func (s *Server) SignatureHelp(ctx context.Context, p *protocol.SignatureHelpParams) (*protocol.SignatureHelp, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := s.loadDocFresh(ctx, p.TextDocument.URI)
	if snap.mod == nil || snap.res == nil {
		return nil, nil
	}
	t := snap.fileOf(uriToPath(p.TextDocument.URI))
	if t == nil {
		return nil, nil
	}
	pos := offset(t.File, p.Position)
	call, active := enclosingCall(t, pos)
	if call == 0 {
		return nil, nil
	}
	info := snap.res.File(t)
	ent := info.Calls[call].Callee
	if ent == 0 {
		ent = info.Uses[t.View(call).AsCall().Callee().ID()]
	}
	if ent == 0 || snap.res.Entity(ent).Kind != sem.EntFn {
		return nil, nil
	}
	fn := snap.res.Fn(ent)
	label, params := signatureLabel(snap.res, ent)
	sig := protocol.SignatureInformation{Label: label, Parameters: params}
	if doc := syntax.DocText(snap.res.Tree(snap.res.Entity(ent).File), snap.res.Entity(ent).Node); doc != "" && snap.res.Entity(ent).File != 0 {
		sig.Documentation = protocol.String(doc)
	}
	// Plan is nil while the call is still being typed (e.g. a missing
	// arg trips the arity check), so fall back to counting raw children.
	if plan := info.Calls[call].Plan; plan != nil {
		active = activeFromPlan(t, call, active, plan)
	} else if info.Calls[call].Piped != 0 {
		active++
	}
	zero := uint32(0)
	param := uint32(min(active, max(len(fn.Params)-1, 0)))
	return &protocol.SignatureHelp{Signatures: []protocol.SignatureInformation{sig}, ActiveSignature: &zero, ActiveParameter: protocol.NewNullable(param)}, nil
}

// signatureLabel renders the label and parameter labels from the same
// spellings so each parameter label is a substring of the signature.
func signatureLabel(res *sem.Result, ent sem.EntityID) (string, []protocol.ParameterInformation) {
	fn := res.Fn(ent)
	params := make([]string, 0, len(fn.Params))
	infos := make([]protocol.ParameterInformation, 0, len(fn.Params))
	for _, prm := range fn.Params {
		e := res.Entity(prm)
		label := e.Name + ": " + res.ParamTypeString(prm)
		if e.File != 0 && e.Node != 0 {
			if tree := res.Tree(e.File); tree != nil {
				if def := tree.View(e.Node).AsParam().Default(); def.Valid() {
					sp := def.Span()
					label += " = " + string(tree.File.Src[sp.Start:sp.End])
				}
			}
		}
		params = append(params, label)
		infos = append(infos, protocol.ParameterInformation{Label: protocol.String(label)})
	}
	desc := describe(res, ent, 0)
	generics := ""
	if len(fn.TypeParams) > 0 {
		names := make([]string, len(fn.TypeParams))
		for i, p := range fn.TypeParams {
			names[i] = res.Entity(p).Name
		}
		generics = "[" + strings.Join(names, ", ") + "]"
	}
	start := strings.Index(desc, "fn ")
	if start < 0 {
		start = 0
	}
	relOpen := strings.IndexByte(desc[start:], '(')
	if relOpen < 0 {
		return desc, infos
	}
	open := start + relOpen
	close := matchingParen(desc, open)
	if close < 0 {
		return desc, infos
	}
	return desc[:open] + generics + "(" + strings.Join(params, ", ") + desc[close:], infos
}

func matchingParen(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// enclosingCall finds the innermost call whose argument list holds the
// cursor and counts the arguments before it; a call still missing its
// closing parenthesis is found through its recovered argument list.
func enclosingCall(t *syntax.Tree, pos token.Pos) (syntax.NodeID, int) {
	best, bestLen := syntax.NodeID(0), -1
	active := 0
	for v := range t.All() {
		if v.Kind() != syntax.CallExpr {
			continue
		}
		n, c := v.ID(), v.AsCall()
		open := c.Args().Open()
		if !open.Valid() {
			continue
		}
		openSpan := open.Span()
		if pos <= openSpan.Start {
			continue
		}
		close, closed := callParenClose(t, open.Index())
		if closed {
			if pos > close {
				continue
			}
		} else if pos < openSpan.End {
			continue
		}
		sp := v.Span()
		if bestLen >= 0 && sp.Len() >= bestLen {
			continue
		}
		best, bestLen = n, sp.Len()
		active = 0
		for a := range c.Args().Views() {
			if a.Span().End < pos {
				active++
			}
		}
		if active > 0 && !hasCommaToken(t, open.Index(), pos) {
			active = 0
		}
	}
	return best, active
}

// callParenClose finds the token closing the parenthesis opened at open.
func callParenClose(t *syntax.Tree, open uint32) (token.Pos, bool) {
	depth := 0
	for i := int(open); i < len(t.Toks); i++ {
		switch t.Toks[i].Kind {
		case token.LParen:
			depth++
		case token.RParen:
			depth--
			if depth == 0 {
				return t.Toks[i].Span.Start, true
			}
		case token.EOF:
			return 0, false
		}
	}
	return 0, false
}

// hasCommaToken reports whether a comma token lies between open and pos;
// commas inside strings and comments are not tokens.
func hasCommaToken(t *syntax.Tree, open uint32, pos token.Pos) bool {
	for i := int(open) + 1; i < len(t.Toks); i++ {
		tk := t.Toks[i]
		if tk.Start >= pos || tk.Kind == token.EOF {
			return false
		}
		if tk.Kind == token.Comma {
			return true
		}
	}
	return false
}

// activeFromPlan maps a source-order argument index to its declared
// parameter position after named arguments reordered the call, falling
// back to sourceIdx when the argument isn't in order yet.
func activeFromPlan(t *syntax.Tree, call syntax.NodeID, sourceIdx int, plan *sem.CallPlan) int {
	raw := t.View(call).AsCall().Args()
	if sourceIdx < 0 || sourceIdx >= raw.Len() {
		return sourceIdx
	}
	arg := raw.ItemID(sourceIdx)
	if t.Kind(arg) == syntax.NamedArg {
		arg = t.View(arg).AsNamedArg().Value().ID()
	}
	for i, e := range plan.Eval {
		if e == arg {
			return plan.Order[i]
		}
	}
	return sourceIdx
}

// DocumentHighlight marks every use of the entity under the cursor in the
// current file, its declaration included.
func (s *Server) DocumentHighlight(ctx context.Context, p *protocol.DocumentHighlightParams) ([]protocol.DocumentHighlight, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, res, t, _, ent := s.entityAtResult(ctx, p.TextDocumentPositionParams, true)
	if t == nil || ent == 0 {
		return nil, nil
	}
	out := []protocol.DocumentHighlight{}
	if e := res.Entity(ent); e.File != 0 && e.Tok != 0 && res.Tree(e.File) == t {
		out = append(out, protocol.DocumentHighlight{Range: spanRange(t.File, t.Toks[e.Tok].Span), Kind: protocol.DocumentHighlightKindText})
	}
	info := res.File(t)
	seen := map[token.Span]bool{}
	for n, use := range info.Uses {
		if sp := nameSpan(t, syntax.NodeID(n)); use == ent && !seen[sp] {
			seen[sp] = true
			out = append(out, protocol.DocumentHighlight{Range: spanRange(t.File, sp), Kind: protocol.DocumentHighlightKindText})
		}
	}
	return out, nil
}
