package verify

import (
	"strings"

	"kigumi/internal/compiler/mir/instance"
	midir "kigumi/internal/compiler/mir/ir"
	opdef "kigumi/internal/compiler/mir/ops"
	"kigumi/internal/compiler/sem"
)

func (p *verifier) verifyBuiltins(f *midir.Func) *Error {
	for bid, blk := range f.Blocks {
		bid := midir.BlockID(bid)
		for i, in := range blk.Insts {
			if in.Op != midir.OpBuiltin {
				continue
			}
			if msg := p.builtinMismatch(f, in); msg != "" {
				return fail("builtins", bid, i, "%s", msg)
			}
		}
	}
	return nil
}

func (p *verifier) builtinMismatch(f *midir.Func, in midir.Inst) string {
	spec, ok := opdef.BuiltinFor(in.Str)
	if !ok {
		return "no runtime entry \"" + in.Str + "\""
	}
	if len(in.Args) < spec.Min || len(in.Args) > len(spec.Args) && !spec.Variadic {
		return in.Str + " takes " + itoa(spec.Min) + " to " + itoa(len(spec.Args)) + " arguments, got " + itoa(len(in.Args))
	}
	if msg := p.iterMismatch(f, in); msg != "" {
		return msg
	}
	for k, a := range in.Args {
		if msg := p.builtinArgMismatch(in.Str, k, spec.Args[min(k, len(spec.Args)-1)], f.Locals[a].Type); msg != "" {
			return msg
		}
	}
	if msg := p.builtinResultMismatch(spec, f.Locals[in.Dst].Type); msg != "" && in.Op.Yields() {
		return in.Str + " " + msg
	}
	if msg := p.typeBuiltinMismatch(f, in); msg != "" {
		return msg
	}
	return ""
}

// Backends trust these fields, so a malformed type builtin must be rejected here.
func (p *verifier) typeBuiltinMismatch(f *midir.Func, in midir.Inst) string {
	tt := p.R.Types
	ty := func(l midir.LocalID) sem.TypeID { return f.Locals[l].Type }
	switch in.Str {
	case "type.param":
		if !tt.IsRtType(ty(in.Dst)) {
			return "type.param yields " + p.R.TypeString(ty(in.Dst)) + ", not a runtime type"
		}
		if !tt.IsRtType(ty(in.Args[0])) {
			return "type.param reads " + p.R.TypeString(ty(in.Args[0])) + ", which is not a runtime type"
		}
		if !f.HasEnv || in.Args[0] != f.Env {
			return "type.param reads an environment this function does not have"
		}
		n := tt.Node(f.EnvType)
		if n.Kind != sem.KNamed || in.Index < 0 || in.Index >= len(n.Args) {
			return "type.param indexes type argument " + itoa(in.Index) + " of " + p.R.TypeString(f.EnvType)
		}
	case "type.arg", "type.const":
		if t := p.DerefAll(ty(in.Args[0])); !p.looseType(t) && tt.Kind(t) != sem.KIface {
			return in.Str + " reads " + p.R.TypeString(ty(in.Args[0])) + ", which is not a boxed value"
		}
		if len(in.Holes) != 1 {
			return in.Str + " opens " + itoa(len(in.Holes)) + " type parameters, not one"
		}
		info := p.typeParamInfo(in.Holes[0])
		if info == nil || info.IsLifetime {
			return in.Str + " opens an invalid type parameter"
		}
		if in.Str == "type.arg" {
			if info.IsConst {
				return "type.arg opens const parameter " + p.R.Entity(in.Holes[0]).Name
			}
			if !tt.IsRtType(ty(in.Dst)) {
				return "type.arg yields " + p.R.TypeString(ty(in.Dst)) + ", not a runtime type"
			}
		} else {
			if !info.IsConst {
				return "type.const opens type parameter " + p.R.Entity(in.Holes[0]).Name + ", not a const"
			}
			if !p.compatible(info.ConstType, ty(in.Dst)) {
				return "type.const yields " + p.R.TypeString(ty(in.Dst)) + ", not " + p.R.TypeString(info.ConstType)
			}
		}
		n, ok := p.typeArgCount(in.Ent)
		if !ok || in.Index < 0 || in.Index >= n {
			return in.Str + " indexes type argument " + itoa(in.Index) + " of " + p.entityName(in.Ent)
		}
	case "type.of":
		if in.Type == 0 || in.Type == sem.TyPoison {
			return "type.of names no type"
		}
		if !tt.IsRtType(ty(in.Dst)) {
			return "type.of yields " + p.R.TypeString(ty(in.Dst)) + ", not a runtime type"
		}
		if len(in.Holes) != len(in.Args) {
			return "type.of has " + itoa(len(in.Holes)) + " holes and " + itoa(len(in.Args)) + " arguments"
		}
		params := instance.Params(p.R, in.Type)
		seen := map[sem.EntityID]bool{}
		for i, h := range in.Holes {
			info := p.typeParamInfo(h)
			if info == nil || info.IsLifetime {
				return "type.of opens an invalid type parameter"
			}
			if seen[h] {
				return "type.of opens parameter " + p.R.Entity(h).Name + " twice"
			}
			seen[h] = true
			got := ty(in.Args[i])
			if info.IsConst {
				if !tt.IsRtType(got) && !p.compatible(info.ConstType, got) {
					return "type.of passes " + p.R.TypeString(got) + " for const parameter " + p.R.Entity(h).Name
				}
			} else if !tt.IsRtType(got) {
				return "type.of passes " + p.R.TypeString(got) + " for type parameter " + p.R.Entity(h).Name
			}
		}
		for _, q := range params {
			if !seen[q] {
				return "type.of omits parameter " + p.R.Entity(q).Name + " of " + p.R.TypeString(in.Type)
			}
		}
		if len(seen) != len(params) {
			return "type.of opens a parameter " + p.R.TypeString(in.Type) + " does not name"
		}
	}
	return ""
}

func (p *verifier) typeParamInfo(id sem.EntityID) *sem.TypeParamInfo {
	if id == 0 || int(id) >= len(p.R.Entities) || p.R.Entities[id].Kind != sem.EntTypeParam {
		return nil
	}
	return p.R.TypeParam(id)
}

func (p *verifier) typeArgCount(ent sem.EntityID) (int, bool) {
	if ent == 0 || int(ent) >= len(p.R.Entities) {
		return 0, false
	}
	e := p.R.Entity(ent)
	switch e.Kind {
	case sem.EntType:
		return len(p.R.TypeDecl(ent).Params), true
	case sem.EntAlias:
		if e.Type == 0 {
			return 0, true
		}
		return len(p.R.Types.Node(e.Type).Args), true
	}
	return 0, false
}

func (p *verifier) entityName(ent sem.EntityID) string {
	if ent == 0 || int(ent) >= len(p.R.Entities) {
		return "entity " + itoa(int(ent)) + " (out of range)"
	}
	return p.R.Entity(ent).Name
}

func (p *verifier) builtinArgMismatch(name string, k int, want opdef.ClassSet, got sem.TypeID) string {
	got = p.R.UnderlyingRepr(p.DerefAll(got))
	switch {
	case p.looseType(got):
	case want == opdef.ClassString.Set() && !p.compatible(sem.TyString, got):
		return name + " takes " + p.R.TypeString(got) + " as argument " + itoa(k) + ", not a String"
	case want == opdef.ClassInt.Set() && !p.R.Types.IsInteger(got) && got != sem.TyUntypedInt:
		return name + " indexes with " + p.R.TypeString(got)
	}
	return ""
}

func (p *verifier) builtinResultMismatch(spec opdef.BuiltinSpec, got sem.TypeID) string {
	var want sem.TypeID
	switch spec.Result {
	case opdef.ClassUnit.Set():
		want = sem.TyUnit
	case opdef.ClassBool.Set():
		want = sem.TyBool
	case opdef.ClassInt.Set():
		if t := p.R.UnderlyingRepr(p.DerefAll(got)); !p.looseType(t) && !p.R.Types.IsInteger(t) {
			return "yields " + p.R.TypeString(got) + ", not an integer"
		}
		return ""
	default:
		return ""
	}
	if !p.looseType(got) && !p.compatible(want, got) {
		return "yields " + p.R.TypeString(got) + ", not " + p.R.TypeString(want)
	}
	return ""
}

func (p *verifier) iterMismatch(f *midir.Func, in midir.Inst) string {
	if !strings.HasPrefix(in.Str, "iter.") || len(in.Args) == 0 {
		return ""
	}
	t := p.R.UnderlyingRepr(p.DerefAll(f.Locals[in.Args[0]].Type))
	switch p.R.Types.Kind(t) {
	case sem.KNamed, sem.KParam, sem.KVar, sem.KUntyped, sem.KPoison, sem.KIface:
		return ""
	}
	if t == sem.TyString || t == sem.TyBytes || p.looseType(t) {
		return ""
	}
	return in.Str + " walks " + p.R.TypeString(t)
}
