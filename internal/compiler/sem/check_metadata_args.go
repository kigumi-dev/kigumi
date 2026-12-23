package sem

import (
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
)

func (r *Result) checkMetadataArguments() {
	for id := r.loEnt(); id < len(r.Entities); id++ {
		e := r.Entities[id]
		if e.File == 0 || e.Flags&EfPoison != 0 {
			continue
		}
		var refs []MetaRef
		switch e.Kind {
		case EntType:
			refs = r.typeDecl(EntityID(id)).Metadata
		case EntFn:
			refs = r.Fn(EntityID(id)).Metadata
		case EntConst:
			refs = r.constInfo(EntityID(id)).Metadata
		case EntStatic:
			refs = r.Static(EntityID(id)).Metadata
		case EntParam:
			refs = r.local(EntityID(id)).Metadata
		case EntField:
			refs = r.field(EntityID(id)).Metadata
		case EntVariant:
			refs = r.variant(EntityID(id)).Metadata
		}
		for i := range refs {
			if !refs[i].Unresolved {
				r.checkMetadataArgs(e.File, &refs[i])
			}
		}
	}
}

type metadataArg struct {
	file FileID
	node syntax.NodeID
	want TypeID
}

func (r *Result) checkMetadataArgs(f FileID, m *MetaRef) {
	before := r.metadataDiagnosticCount()
	defer func() { m.Unresolved = m.Unresolved || r.metadataDiagnosticCount() != before }()
	var edges []EffectEdge
	c := r.newChecker(f, 0, r.fileScopes[f], TyUnit, &edges)
	values, ok := c.metadataArgs(m)
	if !ok {
		return
	}
	for _, arg := range values {
		v, ok := r.evalConstIn(arg.file, arg.node, c.vars.resolve(arg.want))
		if !ok {
			m.Unresolved = true
			return
		}
		tok := c.t.View(m.Node).Tok().Index()
		if arg.file == f {
			tok = c.t.View(arg.node).Tok().Index()
		}
		// Declaration defaults must not retain an individual use's inferred type.
		node := c.t.AddDefaultArg(tok)
		c.growTables()
		c.info.Literals[node] = v
		c.coerce(node, r.constType(v), arg.want)
	}
	c.finish()
	if r.metadataDiagnosticCount() != before {
		return
	}
	for _, arg := range values {
		want := c.vars.resolve(arg.want)
		v, ok := r.evalConstIn(arg.file, arg.node, want)
		if !ok {
			m.Unresolved = true
			return
		}
		v = r.declaredConst(v, want)
		lit, ok := v.literal()
		if !ok {
			r.schemaError(f, m.Node, cMetadataArgument, "use literal values or constant expressions in metadata")
			return
		}
		m.Args = append(m.Args, lit)
		m.ArgTypes = append(m.ArgTypes, want)
	}
}

func (c *checker) metadataArgs(m *MetaRef) ([]metadataArg, bool) {
	info := c.r.Fn(m.Head)
	name := c.r.Entities[m.Head].Name
	args := c.t.View(m.Node).AsMetaItem().Args().AppendIDs(nil)
	for _, arg := range args {
		if c.t.Kind(arg) == syntax.Spread {
			c.r.schemaError(c.f, arg, cMetadataArgument, "write each constant metadata argument explicitly instead of spreading an Array")
			return nil, false
		}
	}
	fixed := len(info.Params)
	sig := c.metadataSignature(m.Node, m.Head)
	sn := c.r.Types.Node(sig)
	variadic := sn.Flags&fnVariadic != 0
	if variadic {
		fixed--
	}
	required := c.r.requiredParams(info.Params, fixed)
	if len(args) < required || !variadic && len(args) > fixed {
		c.r.schemaError(c.f, m.Node, cCallArity, "supply the metadata constructor's required arguments, for example `json.name(\"key\")`", name, arityCount(required, fixed), plural(fixed), len(args))
		return nil, false
	}
	lay := c.layoutNamed(args, c.paramNames(info.Params, fixed))
	if !lay.ok() {
		c.reportNamedLayout(name, lay)
		return nil, false
	}
	var values []metadataArg
	for slot, index := range lay.order {
		arg := metadataArg{file: c.f, want: sn.Args[slot]}
		if index >= 0 {
			arg.node = c.t.View(args[index]).ArgValue().ID()
		} else {
			param := c.r.Entities[info.Params[slot]]
			arg.file = param.File
			arg.node = c.r.tree(param.File).View(param.Node).AsParam().Default().ID()
			if arg.node == 0 {
				c.errAt(m.Node, cArgMissing, name, param.Name)
				return nil, false
			}
		}
		values = append(values, arg)
	}
	for _, index := range lay.tail {
		arg := args[index]
		values = append(values, metadataArg{c.f, arg, c.r.Types.Node(sn.Args[fixed]).Args[0]})
	}
	return values, true
}

func (r *Result) metadataDiagnosticCount() int {
	n := 0
	for i := range r.Files {
		for _, d := range r.Files[i].Diags {
			if d.Severity == diag.Error {
				n++
			}
		}
	}
	return n
}

func (c *checker) metadataSignature(n syntax.NodeID, fn EntityID) TypeID {
	info := c.r.Fn(fn)
	subst := map[EntityID]TypeID{}
	var inst []TypeID
	for _, param := range info.TypeParams {
		typ := c.vars.fresh(n, c.r.Entities[param].Name)
		subst[param] = typ
		inst = append(inst, typ)
	}
	c.deferConstraints(n, info.TypeParams, inst, subst)
	return c.r.Types.Subst(info.Sig, subst)
}
