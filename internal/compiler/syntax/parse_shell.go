package syntax

import (
	"kigumi/internal/lang/token"
)

// shellLit parses `$"..."` into a ShellPlan, reading the source a language character at a time (shellUnitAt) so the
// pieces keep their raw escapes for DecodeShellText.
func (p *parser) shellLit() NodeID {
	dollar := p.expect(token.Dollar)
	if !p.at(token.String) {
		p.errorf("expected string literal after `$`")
		return 0
	}
	if p.toks[p.pos-1].Kind == token.Newline || p.tree.File.Line(p.tok().Start) != p.tree.File.Line(p.toks[dollar].Start) {
		p.errorf("`$` and its string must be on the same line")
	}
	str := p.advance()
	t := p.toks[str]
	sh := &shellParser{p: p, src: p.tree.File.Src, pos: int(t.Start) + 1, end: int(t.End) - 1}
	plan := sh.plan(str)
	return p.tree.add(rawNode{Kind: ShellLit, Tok: dollar, Lhs: str, Rhs: uint32(plan)})
}

type shellParser struct {
	p        *parser
	src      []byte
	pos, end int
}

func (s *shellParser) errorf(start int, msg string) {
	end := max(s.pos, start+1)
	s.p.bag.Add(syntaxError(token.Span{Start: token.Pos(start), End: token.Pos(end)}, msg))
}

func (s *shellParser) plan(tok uint32) NodeID {
	var cmds []NodeID
	afterPipe := false
	pipe := 0
	for {
		s.skipSpace()
		stage := s.pos
		cmd, empty := s.command(tok)
		cmds = append(cmds, cmd)
		s.skipSpace()
		c, n, _ := s.at(s.pos)
		if c != '|' {
			if empty && afterPipe {
				if stage >= s.end {
					stage = pipe
				}
				s.errorf(stage, "pipeline stage needs a command")
			}
			break
		}
		if empty {
			s.errorf(stage, "pipeline stage needs a command")
		}
		afterPipe = true
		pipe = s.pos
		if next, m, _ := s.at(s.pos + n); next == '|' {
			s.errorf(s.pos, "`||` is not part of the portable shell dialect")
			n += m
		}
		s.pos += n
	}
	if s.pos < s.end {
		s.errorf(s.pos, "unsupported shell syntax")
	}
	return s.p.tree.addList(ShellPlan, tok, cmds)
}

func (s *shellParser) skipSpace() {
	for c, n, _ := s.at(s.pos); c == ' ' || c == '\t' || c == '\n'; c, n, _ = s.at(s.pos) {
		s.pos += n
	}
}

func (s *shellParser) command(tok uint32) (NodeID, bool) {
	var parts []NodeID
	for {
		s.skipSpace()
		if s.pos >= s.end {
			break
		}
		c, n, _ := s.at(s.pos)
		next, m, _ := s.at(s.pos + n)
		switch {
		case c == '|':
			return s.p.tree.addList(ShellCmd, tok, parts), len(parts) == 0
		case c == '&' && next == '&':
			s.errorf(s.pos, "`&&` is not part of the portable shell dialect")
			s.pos += n + m
		case c == '&' || c == ';' || c == '(' || c == ')' || c == '`':
			s.errorf(s.pos, "`"+string(c)+"` is not part of the portable shell dialect")
			s.pos += n
		case c == '<' || c == '>' || isDigitRune(c) && s.isRedirectAfterDigits():
			parts = append(parts, s.redirect(tok))
		default:
			before := s.pos
			parts = append(parts, s.word(tok))
			if s.pos == before {
				s.errorf(s.pos, "unexpected character in shell literal")
				s.pos += n
			}
		}
	}
	return s.p.tree.addList(ShellCmd, tok, parts), len(parts) == 0
}

func (s *shellParser) isRedirectAfterDigits() bool {
	i := s.pos
	c, n, _ := s.at(i)
	for ; isDigitRune(c); c, n, _ = s.at(i) {
		i += n
	}
	return c == '<' || c == '>'
}

// maxRedirectFd is far above any file descriptor a real process can have
// open; digits past it stop accumulating so the uint32 fd field can never
// wrap around.
const maxRedirectFd = 1_000_000

func (s *shellParser) redirect(tok uint32) NodeID {
	start := s.pos
	fd := uint32(0)
	hasFd := false
	tooBig := false
	c, n, _ := s.at(s.pos)
	for ; isDigitRune(c); c, n, _ = s.at(s.pos) {
		if fd > maxRedirectFd {
			tooBig = true
		} else {
			fd = fd*10 + uint32(c-'0')
		}
		s.pos += n
		hasFd = true
	}
	if tooBig {
		s.errorf(start, sprintf("redirect file descriptor is too large (max is %d)", maxRedirectFd))
	}
	op := RedirIn
	if c == '>' {
		op = RedirOut
		if !hasFd {
			fd = 1
		}
	}
	s.pos += n
	appendOp := false
	if c, n, _ = s.at(s.pos); c == '>' && op == RedirOut {
		op = RedirAppend
		appendOp = true
		s.pos += n
	} else if c == '<' && op == RedirIn {
		s.errorf(start, "here documents are not supported")
		s.pos += n
	}
	dup := false
	if c, n, _ = s.at(s.pos); c == '&' {
		dup = true
		if appendOp {
			s.errorf(start, "`>>&` mixes an append redirect with file descriptor duplication")
		}
		s.pos += n
		if op == RedirIn {
			op = RedirDupIn
		} else {
			op = RedirDupOut
		}
	}
	s.skipSpace()
	if c, n, _ = s.at(s.pos); n == 0 || isShellBreak(c) {
		s.errorf(start, "redirect needs a target")
		return s.p.tree.addRec(ShellRedirect, tok, []uint32{op, fd, 0})
	}
	target := s.word(tok)
	if dup && !s.numericRedirectTarget(target) {
		s.errorf(start, "file descriptor duplication needs a numeric target")
	}
	return s.p.tree.addRec(ShellRedirect, tok, []uint32{op, fd, uint32(target)})
}

// numericRedirectTarget reports whether a `<&` / `>&` target is one text piece
// that decodes to digits, the only file descriptor form the plan runtime can
// duplicate. A quoted or interpolated name would not name a descriptor.
func (s *shellParser) numericRedirectTarget(target NodeID) bool {
	parts := s.p.tree.List(target)
	if parts.Len() != 1 || parts.At(0).Kind() != ShellText {
		return false
	}
	text := parts.At(0).AsShellText()
	value := DecodeShellText(s.src[text.Start():text.End()], text.Quote())
	if value == "" {
		return false
	}
	for i := range len(value) {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}
