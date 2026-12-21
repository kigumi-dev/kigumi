package sem

import "kigumi/internal/compiler/syntax"

// typeMember resolves `Type.name`: an associated function or a variant.
func (c *checker) typeMember(n syntax.NodeID, base headRef, name string) headRef {
	e := &c.r.Entities[base.ent]
	if e.Kind != EntType {
		c.errAt(n, cMemberNotFound, c.r.entityName(base.ent), name)
		return headRef{kind: headNone}
	}
	info := c.r.typeDecl(base.ent)
	if set, ok := info.Members[name]; ok {
		recvType := TypeID(0)
		if len(info.Params) == len(base.args) && len(info.Params) > 0 {
			recvType = c.r.Types.Named(base.ent, base.args)
		}
		members := c.visibleMembers(set)
		if recvType != 0 {
			members = c.visibleMembersFor(recvType, set)
		}
		if len(members) == 0 {
			pkg := c.r.Packages[c.r.Entities[c.r.Overloads[set].Members[0]].Pkg].Path
			c.errAtHelp(n, hiddenMemberHelp(name, pkg), cMemberNotFound, c.r.entityName(base.ent), name)
			return headRef{kind: headNone}
		}
		if c.arrayInternal(n, base.ent, members) {
			return headRef{kind: headNone}
		}
		for _, m := range members {
			c.r.useEntity(c.f, n, m)
		}
		if len(members) == 1 && c.r.Fn(members[0]).Recv != RecvNone {
			c.errAt(n, cAssocIsMethod, name, name)
			return headRef{kind: headNone}
		}
		if len(members) == 1 {
			c.info.Uses[n] = members[0]
			return headRef{kind: headFn, ent: members[0], set: set, args: base.args}
		}
		return headRef{kind: headSet, set: set, args: base.args}
	}
	for _, v := range info.Variants {
		if c.r.Entities[v].Name == name {
			c.r.useEntity(c.f, n, v)
			c.info.Uses[n] = v
			return headRef{kind: headVariant, ent: v, args: base.args}
		}
	}
	if c.r.findField(base.ent, name) != 0 {
		c.errAt(n, cFieldOnType, name)
		return headRef{kind: headNone}
	}
	if set, ok := info.Members[name]; ok {
		pkg := c.r.Packages[c.r.Entities[c.r.Overloads[set].Members[0]].Pkg].Path
		c.errAtHelp(n, hiddenMemberHelp(name, pkg), cMemberNotFound, c.r.entityName(base.ent), name)
		return headRef{kind: headNone}
	}
	c.errMissingMember(n, base.ent, name, c.memberNames(base.ent, associatedMember), c.r.entityName(base.ent), name)
	return headRef{kind: headNone}
}
