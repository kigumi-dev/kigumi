package sem

import (
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func (c *checker) stringConcat(n, lhs, rhs syntax.NodeID) TypeID {
	set := c.r.memberSet(TyString, "concat")
	if set != 0 {
		for _, m := range c.r.Overloads[set].Members {
			if c.r.Packages[c.r.Entities[m].Pkg].Path != "std/prelude" {
				continue
			}
			c.r.useEntity(c.f, n, m)
			c.coerce(lhs, c.info.Types[lhs], TyString)
			ret := c.callFn(n, m, nil, []syntax.NodeID{rhs}, TyString, TyString, lhs)
			call := c.info.Calls[n]
			call.Kind, call.Op, call.OpText = CallOperator, token.Plus, "+"
			c.info.Calls[n] = call
			return ret
		}
	}
	c.errAtHelp(n, "use a standard library that provides `String.concat`", cLangItemMissing, "String.concat", "std/prelude")
	return TyPoison
}
