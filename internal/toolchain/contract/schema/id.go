package schema

import "kigumi/internal/compiler/sem"

// declID never uses a process-local EntityID ordinal, so reordering the
// same source leaves it unchanged.
func declID(pkg, kind, name string) string {
	return pkg + "#" + kind + ":" + name
}

// entityID is declID plus the overload signature, so overloads of one name differ.
func entityID(res *sem.Result, ent sem.EntityID, pkg, kind, name string) string {
	id := declID(pkg, kind, name)
	if sig := res.DeclID(ent).Sig; sig != "" {
		id += "#" + sig
	}
	return id
}

// memberID extends a declaration's stable ID to one of its params, fields
// or variants.
func memberID(decl string, name string) string {
	return decl + "." + name
}

// typeParamID names a generic binder under its declaration, separate from
// value members so a type parameter and a field may share a spelling.
func typeParamID(decl, name string) string {
	return decl + "#typeparam:" + name
}

func declKind(res *sem.Result, e sem.EntityID) (Kind, string) {
	ent := res.Entity(e)
	switch ent.Kind {
	case sem.EntFn:
		if res.Fn(e).Owner != 0 {
			return KindMethod, res.Entity(res.Fn(e).Owner).Name + "." + ent.Name
		}
		return KindFn, ent.Name
	case sem.EntType:
		return KindType, ent.Name
	case sem.EntConst:
		return KindConst, ent.Name
	case sem.EntStatic:
		return KindStatic, ent.Name
	case sem.EntInterface:
		return KindInterface, ent.Name
	}
	return "", ""
}

// declRefOf names ent by the same package+name pair declID hashes.
func declRefOf(res *sem.Result, ent sem.EntityID) *DeclRef {
	if ent == 0 {
		return nil
	}
	e := res.Entity(ent)
	if e.Kind == sem.EntTypeParam {
		if e.Parent != 0 {
			if parent := declRefOf(res, e.Parent); parent != nil {
				return &DeclRef{ID: typeParamID(parent.ID, e.Name), Package: parent.Package, Name: e.Name}
			}
		}
		pkg := builtinPkg
		if e.Pkg != 0 && int(e.Pkg) < len(res.Packages) {
			pkg = res.Packages[e.Pkg].Path
		}
		return &DeclRef{ID: declID(pkg, "typeparam", e.Name), Package: pkg, Name: e.Name}
	}
	pkg := ""
	if e.Pkg == 0 {
		pkg = builtinPkg
	} else if int(e.Pkg) < len(res.Packages) {
		pkg = res.Packages[e.Pkg].Path
	}
	_, name := declKind(res, ent)
	if name == "" {
		name = e.Name
	}
	return &DeclRef{ID: entityID(res, ent, pkg, string(entKindTag(res, ent)), name), Package: pkg, Name: name}
}

func entKindTag(res *sem.Result, ent sem.EntityID) Kind {
	k, _ := declKind(res, ent)
	return k
}

func visibilityOf(level sem.VisLevel) Visibility {
	switch level {
	case sem.VisPub:
		return VisPub
	case sem.VisModule:
		return VisModule
	case sem.VisSuper, sem.VisIn:
		return VisSuper
	default:
		return VisPrivate
	}
}
