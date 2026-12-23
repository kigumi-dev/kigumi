package sem

import "kigumi/internal/compiler/syntax"

// declareNominalAttrs runs before declareAttrs so isSchema and deriveIface
// see every nominal declaration regardless of entity order.
func (r *Result) declareNominalAttrs() {
	for id := r.loEnt(); id < len(r.Entities); id++ {
		e := &r.Entities[id]
		if e.File == 0 || e.Flags&EfPoison != 0 {
			continue
		}
		t := r.tree(e.File)
		var attrs syntax.NodeID
		switch e.Kind {
		case EntType:
			attrs = typeDecl(t, e.Node).Attrs
		case EntInterface:
			attrs = ifaceDecl(t, e.Node).Attrs
		default:
			continue
		}
		for a := range t.List(attrs).IDs() {
			if t.Kind(a) == syntax.UnsafeGuarantee {
				continue
			}
			switch name := t.View(a).AsAttr().Path().Join("."); {
			case e.Kind == EntType && name == "schema":
				r.schemaAttr(EntityID(id), e.File, a)
			case e.Kind == EntInterface && name == "derivable":
				r.derivableAttr(EntityID(id), e.File, a)
			}
		}
	}
}

// declareAttrs validates `@impl(...)` targets and `layout(...)` clauses and
// rejects every other attribute.
func (r *Result) declareAttrs() {
	for id := r.loEnt(); id < len(r.Entities); id++ {
		e := &r.Entities[id]
		if e.File == 0 || e.Flags&EfPoison != 0 {
			continue
		}
		t := r.tree(e.File)
		switch e.Kind {
		case EntType, EntAlias:
			s := typeDecl(t, e.Node)
			r.implAttrs(EntityID(id), s.Attrs)
			ug := r.extractGuarantee(e.File, s.Attrs)
			if e.Kind == EntType {
				info := r.typeDecl(EntityID(id))
				info.Metadata = r.metaAttrs(e.File, s.Attrs, true, "declaration")
				for _, fld := range info.Fields {
					r.field(fld).Metadata = r.checkSchemas(e.File, r.field(fld).Metadata, "field")
				}
				for _, v := range info.Variants {
					r.variant(v).Metadata = r.checkSchemas(e.File, r.variant(v).Metadata, "variant")
				}
				r.declareGuarantee(EntityID(id), ug)
			} else {
				r.rejectMetadataAttrs(e.File, s.Attrs, "type aliases")
				if ug != 0 {
					r.errAt(e.File, ug, cUnsafeGuaranteeWrongTarget)
				}
			}
			r.resolveLinkSection(e.File, s.Attrs, false, false)
			r.resolveForeignFacts(e.File, s.Attrs, false)
		case EntFn:
			s := fnDecl(t, e.Node)
			if r.Entities[e.Parent].Kind == EntInterface {
				r.rejectDeclarationAttrs(e.File, s.Attrs, "interface requirements", false)
				r.rejectGuarantee(e.File, s.Attrs)
				r.resolveLinkSection(e.File, s.Attrs, false, false)
				r.resolveForeignFacts(e.File, s.Attrs, false)
				if s.Params != 0 {
					for p := range t.List(s.Params).IDs() {
						r.rejectDeclarationAttrs(e.File, param(t, p).Attrs, "interface requirement parameters", false)
						r.resolveLinkSection(e.File, param(t, p).Attrs, false, false)
						r.resolveForeignFacts(e.File, param(t, p).Attrs, false)
						r.rejectGuarantee(e.File, param(t, p).Attrs)
					}
				}
				continue
			}
			info := r.Fn(EntityID(id))
			info.Metadata = r.metaAttrs(e.File, s.Attrs, false, "declaration")
			r.declareFnGuarantee(EntityID(id), s.Attrs)
			ls := r.resolveLinkSection(e.File, s.Attrs, info.Abi != "" || info.Export != "", s.Body != 0)
			info.LinkName, info.Section = ls.LinkName, ls.Section
			blocking, allocNone := r.resolveForeignFacts(e.File, s.Attrs, info.Abi != "" && s.Body == 0)
			info.Blocking, info.AllocNone = info.Blocking || blocking, info.AllocNone || allocNone
			for _, p := range info.Params {
				pAttrs := param(t, r.Entities[p].Node).Attrs
				r.local(p).Metadata = r.metaAttrs(e.File, pAttrs, false, "parameter")
				r.rejectGuarantee(e.File, pAttrs)
				r.resolveLinkSection(e.File, pAttrs, false, false)
				r.resolveForeignFacts(e.File, pAttrs, false)
			}
		case EntInterface:
			r.rejectDeclarationAttrs(e.File, ifaceDecl(t, e.Node).Attrs, "interfaces", true)
			r.resolveLinkSection(e.File, ifaceDecl(t, e.Node).Attrs, false, false)
			r.resolveForeignFacts(e.File, ifaceDecl(t, e.Node).Attrs, false)
			r.rejectGuarantee(e.File, ifaceDecl(t, e.Node).Attrs)
		case EntConst:
			s := constDecl(t, e.Node)
			r.constInfo(EntityID(id)).Metadata = r.metaAttrs(e.File, s.Attrs, false, "declaration")
			r.rejectGuarantee(e.File, s.Attrs)
			r.resolveLinkSection(e.File, s.Attrs, false, false)
			r.resolveForeignFacts(e.File, s.Attrs, false)
		case EntContextKey:
			attrs := contextKeyDecl(t, e.Node).Attrs
			r.rejectDeclarationAttrs(e.File, attrs, "context keys", false)
			r.rejectGuarantee(e.File, attrs)
			r.resolveLinkSection(e.File, attrs, false, false)
			r.resolveForeignFacts(e.File, attrs, false)
		case EntStatic:
			s := staticDecl(t, e.Node)
			info := r.Static(EntityID(id))
			info.Metadata = r.metaAttrs(e.File, s.Attrs, false, "declaration")
			r.rejectGuarantee(e.File, s.Attrs)
			ls := r.resolveLinkSection(e.File, s.Attrs, info.Owner != StaticOwned, info.Owner != StaticExtern)
			info.LinkName, info.Section = ls.LinkName, ls.Section
			r.resolveForeignFacts(e.File, s.Attrs, false)
		}
	}
}

func (r *Result) implAttrs(id EntityID, list syntax.NodeID) {
	if list == 0 {
		return
	}
	e := &r.Entities[id]
	f := e.File
	t := r.tree(f)
	scope := r.declScope(id)
	for a := range t.List(list).IDs() {
		if t.Kind(a) == syntax.UnsafeGuarantee {
			continue
		}
		attr := t.View(a).AsAttr()
		name := attr.Path().Join(".")
		if name == "linkName" || name == "section" || name == "blocking" || name == "alloc" {
			continue
		}
		if name == "provides" {
			if e.Kind != EntType {
				r.rejectProvides(f, a)
			}
			continue
		}
		if name == "schema" {
			// declareNominalAttrs already applied this to an EntType; an
			// alias never qualifies.
			if e.Kind != EntType {
				r.errAt(f, a, cSchemaWrongTarget)
			}
			continue
		}
		if name != "impl" {
			// Dotted metadata is collected by metaAttrs.
			if attr.Path().Len() == 1 {
				r.errAt(f, a, cAttrUnknown, name)
			}
			continue
		}
		if e.Kind == EntAlias {
			r.errAt(f, a, cImplOnAlias)
			continue
		}
		for arg := range attr.Args().IDs() {
			if ty, ok := r.implTarget(f, scope, arg); ok {
				r.typeDecl(id).Impls = append(r.typeDecl(id).Impls, ImplAssert{Iface: ty, Node: arg})
			}
		}
	}
}

// implTarget reads an `@impl` argument naming an interface instance.
func (r *Result) implTarget(f FileID, scope ScopeID, n syntax.NodeID) (TypeID, bool) {
	ent, args, ok := r.exprAsTypeRef(f, scope, n)
	if !ok {
		return 0, false
	}
	switch r.Entities[ent].Kind {
	case EntInterface:
		if !r.checkArity(f, n, ent, len(r.iface(ent).Params), len(args)) {
			return 0, false
		}
		return r.Types.Iface(ent, args), true
	case EntAlias:
		ty := r.instantiateTypeEntity(f, n, ent, args, posConstraint)
		if ty == TyPoison {
			return 0, false
		}
		if r.Types.Kind(ty) != KIface {
			r.errAt(f, n, cImplNotInterface, r.Entities[ent].Name)
			return 0, false
		}
		return ty, true
	case EntConstraint:
		r.errAt(f, n, cImplCompilerKnown, r.Entities[ent].Name)
	default:
		r.errAt(f, n, cImplNotInterface, r.Entities[ent].Name)
	}
	return 0, false
}
