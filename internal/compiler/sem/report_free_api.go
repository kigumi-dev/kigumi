package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

func (c *checker) freeMethodHelp(recv TypeID, name string, args []syntax.NodeID, typeArgs []TypeID) string {
	if len(typeArgs) != 0 {
		return ""
	}
	borrowed := c.r.Types.Kind(recv) == KRef
	if borrowed {
		recv = c.r.Types.Node(recv).Elem
	}
	if recv == TyString {
		switch name {
		case "parseInt", "toInt":
			if len(args) == 0 {
				return c.freeAPIHelp("text", "parseInt(value)") + "; the result is `Int?`"
			}
		case "replace", "tryReplace":
			if c.freeAPIArgs(args, TyString, TyString) {
				return c.freeAPIHelp("text", name+"(value, old, new)")
			}
		}
	}
	if _, ok := c.r.arrayElem(recv); ok && (name == "sort" || name == "sortedBy") {
		if help := c.freeSortHelp(name, args); help != "" {
			return help
		}
	}
	if elem, ok := c.r.arrayElem(recv); ok && elem == TyString && (name == "join" || name == "tryJoin") && c.freeAPIArgs(args, TyString) {
		items := "&items"
		if borrowed {
			items = "items"
		}
		return c.freeAPIHelp("array", name+"("+items+", separator)")
	}
	if numericFreeMethod(recv, name) {
		if name == "abs" && len(args) == 0 {
			return c.freeAPIHelp("math", "abs(value)")
		}
		if name != "abs" && c.freeAPIArgs(args, recv) {
			return c.freeAPIHelp("math", name+"(value, other)")
		}
	}
	return ""
}

func (c *checker) freeSortHelp(name string, args []syntax.NodeID) string {
	switch {
	case name == "sort" && len(args) == 0:
		return "use `xs.sorted()` for an ascending copy, or " + c.freeAPIHelp("array", "sortedBy(&items, order)")
	case name == "sortedBy" && len(args) == 1:
		return c.freeAPIHelp("array", "sortedBy(&items, order)")
	}
	return ""
}

func numericFreeMethod(t TypeID, name string) bool {
	if name == "abs" {
		switch t {
		case TyI8, TyI16, TyI32, TyI64, TyI128, TyIsize, TyU8, TyU16, TyU32, TyU64, TyF32, TyF64:
			return true
		}
	}
	if name == "min" || name == "max" {
		switch t {
		case TyI8, TyI16, TyI32, TyI64, TyIsize, TyU8, TyU16, TyU32, TyU64, TyUsize, TyF64:
			return true
		}
	}
	return false
}

func (c *checker) freeAPIArgs(args []syntax.NodeID, want ...TypeID) bool {
	if len(args) != len(want) {
		return false
	}
	for i, arg := range args {
		if c.t.Kind(arg) == syntax.NamedArg || c.t.Kind(arg) == syntax.Spread {
			return false
		}
		got := c.readThrough(c.vars.resolve(c.info.Types[arg]))
		if got == want[i] {
			continue
		}
		if (got == TyUntypedInt && c.r.Types.IsNumeric(want[i]) || got == TyUntypedFloat && c.r.Types.IsFloat(want[i])) && c.fitsQuiet(c.literalNode(arg), want[i]) {
			continue
		}
		return false
	}
	return true
}

func (c *checker) freeAPIHelp(pkg, call string) string {
	path := "std/" + pkg
	names := c.visibleNames()
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		b, _, found := c.r.lookup(c.scope, name)
		if !found || b.Ent == 0 {
			continue
		}
		e := c.r.Entity(b.Ent)
		if e.Kind == EntImport && e.Target != 0 {
			target := c.r.Entity(e.Target)
			if target.Kind == EntPackage && c.r.Packages[target.Pkg].Path == path {
				return "use the free function `" + name + "." + call + "`"
			}
		}
	}
	alias := pkg
	for suffix := 0; ; suffix++ {
		if _, _, exists := c.r.lookup(c.scope, alias); !exists {
			break
		}
		alias = pkg + itoa(suffix+1)
	}
	return "use the free function `" + alias + "." + call + "` with `import " + alias + " from " + path + "`"
}

func (c *checker) freeAssociatedHelp(callee syntax.NodeID, args []syntax.NodeID) {
	if c.t.Kind(callee) != syntax.MemberExpr || !c.freeAPIArgs(args, TyString) {
		return
	}
	member := c.t.View(callee).AsMember()
	if member.Member().Text() != "parse" {
		return
	}
	base := c.resolveHead(member.Base().ID())
	if base.kind != headType || c.r.Entity(base.ent).Type != TyI64 || c.r.memberSet(TyI64, "parse") != 0 {
		return
	}
	span := c.r.Files[c.f].span(callee)
	for i := range c.info.Diags {
		d := &c.info.Diags[i]
		if d.Code == cMemberNotFound.Num && d.Loc.Span == span {
			d.Help = []string{c.freeAPIHelp("text", "parseInt(value)") + "; the result is `Int?`"}
			return
		}
	}
}
