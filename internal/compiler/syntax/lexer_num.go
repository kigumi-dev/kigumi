package syntax

import "kigumi/internal/lang/token"

func (lx *lexer) lexNumber() {
	start := lx.pos
	kind := token.Int
	if lx.src[lx.pos] == '0' && lx.pos+1 < lx.end {
		switch lx.src[lx.pos+1] {
		case 'x', 'o', 'b':
			lx.pos += 2
			if !lx.digits(lx.src[start+1]) {
				lx.errorf(start, lx.pos, "number needs at least one digit after the base prefix")
			}
			lx.finishNumber(start, kind)
			return
		}
	}
	lx.digits('d')
	if lx.peekByte(0) == '.' && isDigit(lx.peekByte(1)) {
		kind = token.Float
		lx.pos++
		lx.digits('d')
	}
	if c := lx.peekByte(0); c == 'e' || c == 'E' {
		kind = token.Float
		lx.pos++
		if c := lx.peekByte(0); c == '+' || c == '-' {
			lx.pos++
		}
		if !lx.digits('d') {
			lx.errorf(start, lx.pos, "exponent needs digits")
		}
	}
	lx.finishNumber(start, kind)
}

// digits consumes digits of the given base ('d', 'x', 'o', 'b') with `_`
// separators and reports whether at least one digit was seen.
func (lx *lexer) digits(base byte) bool {
	seen := false
	for lx.pos < lx.end {
		c := lx.src[lx.pos]
		if c == '_' {
			lx.pos++
			continue
		}
		if !digitOf(base, c) {
			break
		}
		seen = true
		lx.pos++
	}
	return seen
}

func digitOf(base, c byte) bool {
	switch base {
	case 'b':
		return c == '0' || c == '1'
	case 'o':
		return c >= '0' && c <= '7'
	case 'x':
		return isDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
	}
	return isDigit(c)
}

func (lx *lexer) finishNumber(start int, kind token.Kind) {
	if lx.pos < lx.end && isIdentStart(lx.src[lx.pos]) {
		bad := lx.pos
		for lx.pos < lx.end && (isIdentStart(lx.src[lx.pos]) || isDigit(lx.src[lx.pos])) {
			lx.pos++
		}
		lx.errorf(bad, lx.pos, "numeric literal has no suffix form; annotate the type instead")
	}
	lx.emit(kind, start, lx.pos)
}

// afterMemberDot reports whether the current token directly follows a `.` or
// `?.` member operator, skipping intervening comments.
func (lx *lexer) afterMemberDot() bool {
	for i := len(lx.toks) - 1; i >= 0; i-- {
		switch lx.toks[i].Kind {
		case token.Comment, token.BlockComment:
			continue
		case token.Dot, token.QuestionDot:
			return true
		default:
			return false
		}
	}
	return false
}

// lexTupleIndex scans a numeric member after `.` as a tuple index, keeping
// adjacent projections like `p.1.0` separate and reporting malformed indices.
func (lx *lexer) lexTupleIndex() {
	start := lx.pos
	end := lx.tupleIndexEnd(start)
	lx.pos = end
	text := string(lx.src[start:end])
	if msg, help := tupleIndexProblem(text); msg != "" {
		lx.diags.Add(syntaxError(token.Span{Start: token.Pos(start), End: token.Pos(end)}, msg).WithHelp(help))
	}
	lx.emit(token.Int, start, lx.pos)
}

// tupleIndexEnd consumes the malformed or valid index spelling up to the next
// member dot or operator, including an exponent sign when one follows e/E.
func (lx *lexer) tupleIndexEnd(start int) int {
	pos := start
	for pos < lx.end {
		c := lx.src[pos]
		if isDigit(c) || c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80 {
			pos++
			continue
		}
		break
	}
	if pos < lx.end && pos > start && (lx.src[pos] == '+' || lx.src[pos] == '-') && (lx.src[pos-1] == 'e' || lx.src[pos-1] == 'E') {
		pos++
		for pos < lx.end && (isDigit(lx.src[pos]) || lx.src[pos] == '_') {
			pos++
		}
	}
	return pos
}

func tupleIndexProblem(text string) (string, string) {
	if IsTupleIndexText(text) {
		return "", ""
	}
	help := "write tuple indices as `0` or a nonzero decimal, as in `pair.0` or `pair.1`"
	switch {
	case len(text) > 1 && text[0] == '0' && (text[1] == 'x' || text[1] == 'X' || text[1] == 'o' || text[1] == 'O' || text[1] == 'b' || text[1] == 'B'):
		return "tuple index must be decimal; base prefixes are not allowed", help
	case len(text) > 1 && text[0] == '0' && isDigit(text[1]):
		return "tuple index cannot have a leading zero", help
	case containsByte(text, '_'):
		return "tuple index cannot contain `_`", help
	case containsByte(text, 'e') || containsByte(text, 'E'):
		return "tuple index cannot use exponent notation", help
	case text[0] < '0' || text[0] > '9':
		return "tuple index must be a decimal number", help
	default:
		return "tuple index cannot have a suffix", help
	}
}

func containsByte(s string, c byte) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return true
		}
	}
	return false
}
