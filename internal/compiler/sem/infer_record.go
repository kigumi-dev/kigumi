package sem

import "kigumi/internal/compiler/syntax"

// synthRecord checks a record literal `T { field: v, ..spread }`.
func (c *checker) synthRecord(n syntax.NodeID, want TypeID) TypeID {
	lit := c.t.View(n).AsRecordLit()
	headNode := lit.Head().ID()
	entries := lit.Fields().AppendIDs(nil)
	head := c.resolveHead(headNode)
	switch head.kind {
	case headType:
	case headVariant:
		c.errAt(headNode, cRecordLitVariant, c.r.Entities[head.ent].Name, c.r.Entities[head.ent].Name)
		c.synthEntries(entries)
		return TyPoison
	case headNone:
		c.synthEntries(entries)
		return TyPoison
	default:
		c.errAt(headNode, cRecordLitNotRecord, c.placeName(headNode), "not a type")
		c.synthEntries(entries)
		return TyPoison
	}
	ent := head.ent
	written := len(head.args)
	aliased := c.r.Entities[ent].Kind == EntAlias
	if aliased {
		aliasName := c.r.Entities[ent].Name
		params := c.r.aliasParams[ent]
		args := head.args
		if written > 0 && written != len(params) && !c.hasLifetimeParam(params) {
			c.errAt(headNode, cTypeArgCount, aliasName, len(params), plural(len(params)), written)
			args = nil
		}
		if len(args) == 0 && len(params) > 0 {
			args = make([]TypeID, len(params))
			for i, p := range params {
				if c.r.typeParam(p).IsLifetime {
					args[i] = c.freshLifetime(n, p)
				} else {
					args[i] = c.vars.fresh(n, c.r.Entities[p].Name)
				}
			}
		}
		t := c.r.aliasType(ent)
		if len(params) > 0 {
			subst := make(map[EntityID]TypeID, len(params))
			for i, p := range params {
				if i < len(args) {
					subst[p] = args[i]
				}
			}
			t = c.r.Types.Subst(t, subst)
		}
		if c.r.Types.Kind(t) == KNamed {
			tn := c.r.Types.Node(t)
			ent = tn.Ent
			head.args = tn.Args
		}
	}
	e := &c.r.Entities[ent]
	if e.Kind != EntType || c.r.typeDecl(ent).Form == FormAdt || c.r.typeDecl(ent).Form == FormOpaque || c.r.typeDecl(ent).Form == FormDefined {
		c.errAt(headNode, cRecordLitNotRecord, e.Name, "a "+e.Kind.String())
		c.synthEntries(entries)
		return TyPoison
	}
	c.info.Uses[headNode] = ent
	info := c.r.typeDecl(ent)
	if !aliased && written > 0 && written != len(info.Params) && !c.hasLifetimeParam(info.Params) {
		c.errAt(headNode, cTypeArgCount, e.Name, len(info.Params), plural(len(info.Params)), written)
		head.args = nil
	}
	typeArgs := c.adtArgs(n, ent, head.args)
	result := c.r.Types.Named(ent, typeArgs)
	if want != 0 {
		c.unifyWant(n, result, want)
	}
	subst := map[EntityID]TypeID{}
	for i, p := range info.Params {
		subst[p] = typeArgs[i]
	}
	given := map[EntityID]bool{}
	explicit := map[EntityID]bool{}
	named := c.namedFields(ent, entries)
	spreadOK := true
	bad := false
	for _, entry := range entries {
		en := c.t.View(entry)
		value := en.ArgValue().ID()
		if en.Kind() == syntax.Spread {
			spreadOK = c.spreadEntry(ent, subst, value, given, named) && spreadOK
			continue
		}
		name := en.Tok().Text()
		fld := c.r.findField(ent, name)
		if fld == 0 {
			c.errSuggest(entry, cUnknownField, name, c.memberNames(ent, recordField), e.Name, name)
			c.synth(value)
			bad = true
			continue
		}
		c.r.useEntity(c.f, entry, fld)
		c.info.Uses[entry] = fld
		if explicit[fld] {
			c.errAt(entry, cDuplicateFieldInit, name)
		}
		explicit[fld] = true
		given[fld] = true
		fieldType := c.r.Types.Subst(c.r.Entities[fld].Type, subst)
		start := c.vars.count()
		c.checkFieldArg(value, fieldType)
		c.slotContracts(value, c.r.Entities[fld].Type, subst, erasePos{pos: true, provable: true})
		if fieldType == TyPoison {
			c.vars.poisonFrom(start)
		}
		c.rejectScalarCopyStore(value, fieldType)
		c.rejectFieldValue(value)
		c.checkEscapeStore(value)
	}
	var missing []string
	for _, fld := range info.Fields {
		if !given[fld] {
			missing = append(missing, "`"+c.r.Entities[fld].Name+"`")
		}
	}
	if len(missing) > 0 && spreadOK {
		c.errAt(n, cMissingField, plural(len(missing)), joinComma(missing), e.Name)
		bad = true
	}
	if bad {
		return TyPoison
	}
	c.buildEdge(n, result)
	c.rtBuilt(result)
	c.info.Calls[n] = CallInfo{Kind: CallRecord, Callee: ent, Inst: typeArgs}
	c.touched = append(c.touched, n)
	return result
}

func (c *checker) synthEntries(entries []syntax.NodeID) {
	for _, entry := range entries {
		c.synth(c.t.View(entry).ArgValue().ID())
	}
}

// namedFields collects the fields the literal sets explicitly, wherever the spread sits.
func (c *checker) namedFields(ent EntityID, entries []syntax.NodeID) map[EntityID]bool {
	named := map[EntityID]bool{}
	for _, entry := range entries {
		if en := c.t.View(entry); en.Kind() != syntax.Spread {
			if fld := c.r.findField(ent, en.Tok().Text()); fld != 0 {
				named[fld] = true
			}
		}
	}
	return named
}

// spreadEntry projects the same-named, same-typed, visible fields of the spread
// value that the literal does not name onto the target.
func (c *checker) spreadEntry(target EntityID, subst map[EntityID]TypeID, src syntax.NodeID, given, named map[EntityID]bool) bool {
	st := c.vars.resolve(c.synth(src))
	tt := c.r.Types
	if st == TyPoison {
		return false
	}
	if tt.Kind(st) == KUntyped {
		st = defaultOf(st)
	}
	// Spreading a borrow (`self`, `&S`, `&mut S`) is a logical copy when the
	// referent is Copy: reading its fields can't alias the borrowed value.
	if tt.Kind(st) == KRef {
		if elem := tt.Node(st).Elem; tt.Kind(elem) == KNamed && c.isCopyType(elem) {
			st = elem
		}
	}
	if tt.Kind(st) != KNamed || c.r.typeDecl(tt.Node(st).Ent).Form == FormAdt || c.r.typeDecl(tt.Node(st).Ent).Form == FormOpaque || c.r.typeDecl(tt.Node(st).Ent).Form == FormDefined {
		c.errAt(src, cSpreadNotRecord, st)
		return false
	}
	srcEnt := tt.Node(st).Ent
	supplied := 0
	for _, fld := range c.r.typeDecl(target).Fields {
		name := c.r.Entities[fld].Name
		sf := c.r.findField(srcEnt, name)
		if sf == 0 || named[fld] || given[fld] {
			continue
		}
		want := tt.Subst(c.r.Entities[fld].Type, subst)
		got := c.fieldType(st, sf)
		switch {
		case !c.r.visibleFrom(c.r.Entities[sf].Vis, c.pkg):
			c.errAt(src, cNotVisible, name, c.r.visText(c.r.Entities[sf].Vis), c.r.Packages[c.r.Entities[sf].Pkg].Path)
		case got != want && !c.vars.unify(want, got):
			c.errAt(src, cSpreadFieldType, name, c.vars.resolve(got), c.vars.resolve(want))
		default:
			part := partPath{{Index: c.r.field(sf).Index, Field: true}}
			c.slotContracts(src, c.r.Entities[fld].Type, subst, erasePos{pos: true, provable: true, path: part})
		}
		given[fld] = true
		supplied++
	}
	allNamed := srcEnt == target && len(named) == len(c.r.typeDecl(target).Fields)
	if supplied == 0 && !allNamed {
		c.errAt(src, cSpreadSuppliesNothing, c.r.Entities[target].Name)
	}
	return true
}

func joinComma(items []string) string {
	out := ""
	for i, s := range items {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}

func (c *checker) hasLifetimeParam(params []EntityID) bool {
	for _, p := range params {
		if c.r.typeParam(p).IsLifetime {
			return true
		}
	}
	return false
}
