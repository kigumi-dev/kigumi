package sem

import (
	"strings"

	"kigumi/internal/compiler/syntax"
)

// positionalHelp spells the call without argument names; an argument whose source is cut short by a node span gets the generic hint.
func (c *checker) positionalHelp(call syntax.NodeID, args []syntax.NodeID, arity int) string {
	const generic = "drop the argument names"
	if len(args) != arity {
		return generic
	}
	if c.t.Kind(call) != syntax.CallExpr {
		return generic
	}
	callee, ok := c.balancedSource(c.t.View(call).AsCall().Callee().ID())
	if !ok {
		return generic
	}
	texts := make([]string, len(args))
	for i, v := range c.unwrapNamed(args) {
		if texts[i], ok = c.balancedSource(v); !ok {
			return generic
		}
	}
	return "call it positionally: " + callee + "(" + strings.Join(texts, ", ") + ")"
}

func (c *checker) balancedSource(n syntax.NodeID) (string, bool) {
	sp := c.t.Span(n)
	text := string(c.t.File.Src[sp.Start:sp.End])
	for _, pair := range []string{"()", "[]", "{}"} {
		if strings.Count(text, pair[:1]) != strings.Count(text, pair[1:]) {
			return "", false
		}
	}
	return text, true
}
