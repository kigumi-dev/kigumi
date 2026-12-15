package sem

import "kigumi/internal/lang/universe"

var primTypes = map[string]TypeID{
	"Void": TyUnit, "Never": TyNever, "Bool": TyBool, "Char": TyChar, "String": TyString, "Bytes": TyBytes,
	"i8": TyI8, "i16": TyI16, "i32": TyI32, "i64": TyI64, "i128": TyI128,
	"u8": TyU8, "u16": TyU16, "u32": TyU32, "u64": TyU64, "u128": TyU128,
	"usize": TyUsize, "isize": TyIsize, "f32": TyF32, "f64": TyF64,
	"Int": TyI64, "Float": TyF64, "byte": TyU8,
}

func (r *Result) declareUniverse() {
	u := r.universe
	for _, name := range universe.Primitives {
		id := r.newEntity(Entity{Kind: EntType, Name: name, Type: primTypes[name], Vis: Visibility{Level: VisPub}})
		r.Entities[id].Detail = r.addTypeDecl(TypeDeclInfo{Form: FormOpaque, Members: map[string]OverloadSetID{}, Ops: map[string]OverloadSetID{}, Size: sizeFinite})
		r.define(u, name, Binding{Ent: id})
		r.primEntity[primTypes[name]] = id
	}
	for _, name := range universe.Aliases {
		id := r.newEntity(Entity{Kind: EntAlias, Name: name, Type: primTypes[name], Vis: Visibility{Level: VisPub}})
		r.define(u, name, Binding{Ent: id})
	}
	r.Types.optionEnt = r.declareEnum(u, universe.Option)
	r.Types.resultEnt = r.declareEnum(u, universe.Result)
	r.declareTupleTypes(u)
	// std stubs adopt Array and Error to supply their docs and members.
	r.Types.arrayEnt = r.declareGenericType(u, universe.Array, []string{"T"}, FormOpaque)
	r.Types.futureEnt = r.declareGenericType(u, universe.Future, []string{"T"}, FormOpaque)
	r.Types.errorEnt = r.declareIface(u, universe.Error, nil)
	r.langItems["Error"] = r.Types.errorEnt
	r.langItems["Index"] = r.declareIface(u, universe.Index, []string{"I", "O"})
	for _, name := range universe.Constraints {
		id := r.newEntity(Entity{Kind: EntConstraint, Name: name, Vis: Visibility{Level: VisPub}})
		r.define(u, name, Binding{Ent: id})
	}
	r.declareIntrinsic(u, universe.Panic, 0)
}

func (r *Result) declareGenericType(scope ScopeID, name string, params []string, form TypeForm) EntityID {
	id := r.newEntity(Entity{Kind: EntType, Name: name, Vis: Visibility{Level: VisPub}})
	info := TypeDeclInfo{Form: form, Members: map[string]OverloadSetID{}, Ops: map[string]OverloadSetID{}, Size: sizeFinite}
	for i, p := range params {
		pid := r.newEntity(Entity{Kind: EntTypeParam, Name: p, Parent: id, Vis: Visibility{Level: VisPub}})
		r.Entities[pid].Detail = r.addTypeParam(TypeParamInfo{Index: i})
		r.Entities[pid].Type = r.Types.Param(pid)
		info.Params = append(info.Params, pid)
	}
	r.Entities[id].Detail = r.addTypeDecl(info)
	r.define(scope, name, Binding{Ent: id})
	return id
}

func (r *Result) declareEnum(scope ScopeID, e universe.Enum) EntityID {
	id := r.declareGenericType(scope, e.Name, e.Params, FormAdt)
	info := r.typeDecl(id)
	for i, v := range e.Variants {
		vid := r.newEntity(Entity{Kind: EntVariant, Name: v.Name, Parent: id, Vis: Visibility{Level: VisPub}})
		vi := VariantInfo{Index: i}
		for _, p := range v.Payload {
			vi.Payload = append(vi.Payload, r.Types.Param(info.Params[p]))
			vi.Names = append(vi.Names, "")
		}
		r.Entities[vid].Detail = r.addVariant(vi)
		info.Variants = append(info.Variants, vid)
		r.define(scope, v.Name, Binding{Ent: vid})
	}
	return id
}

func (r *Result) declareIface(scope ScopeID, name string, params []string) EntityID {
	id := r.newEntity(Entity{Kind: EntInterface, Name: name, Vis: Visibility{Level: VisPub}})
	info := InterfaceInfo{}
	for i, p := range params {
		pid := r.newEntity(Entity{Kind: EntTypeParam, Name: p, Parent: id, Vis: Visibility{Level: VisPub}})
		r.Entities[pid].Detail = r.addTypeParam(TypeParamInfo{Index: i})
		r.Entities[pid].Type = r.Types.Param(pid)
		info.Params = append(info.Params, pid)
	}
	self := r.newEntity(Entity{Kind: EntTypeParam, Name: "Self", Parent: id, Vis: Visibility{Level: VisPub}})
	r.Entities[self].Detail = r.addTypeParam(TypeParamInfo{Index: -1})
	r.Entities[self].Type = r.Types.Param(self)
	info.SelfParam = self
	r.Entities[id].Detail = r.addIface(info)
	r.define(scope, name, Binding{Ent: id})
	return id
}

func (r *Result) declareIntrinsic(scope ScopeID, name string, flags EntityFlags) EntityID {
	id := r.newEntity(Entity{Kind: EntIntrinsic, Name: name, Vis: Visibility{Level: VisPub}, Flags: flags})
	r.define(scope, name, Binding{Ent: id})
	return id
}

func (r *Result) lookupUniverse(name string) EntityID {
	b, _, ok := r.lookup(r.universe, name)
	if !ok {
		return 0
	}
	return b.Ent
}
