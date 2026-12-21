package sem

// bindIfaceConstraints fixes interface arguments from the witnesses of an already concrete bounded type.
// from limits it to one call's constraints; report names the bound on variables left open.
func (c *checker) bindIfaceConstraints(from int, report bool) {
	for {
		bounds := c.openIfaceBounds(from)
		mark := c.vars.mark()
		conflict := false
		for i := range bounds {
			bounds[i].why, bounds[i].clash = c.bindWitnessSigs(bounds[i].arg, bounds[i].iface)
			conflict = conflict || bounds[i].clash
		}
		if conflict {
			c.vars.rollback(mark)
			for i := range bounds {
				if !bounds[i].clash {
					bounds[i].why = "another bound on `" + c.r.TypeString(bounds[i].arg) + "` conflicts"
				}
			}
		}
		if report {
			c.noteIfaceMisses(bounds)
		}
		if conflict || c.vars.mark() == mark {
			return
		}
	}
}

type ifaceBound struct {
	arg, iface TypeID
	text       string
	why        string
	clash      bool
}

// openIfaceBounds lists the interface bounds on a concrete type that still mention unresolved variables.
func (c *checker) openIfaceBounds(from int) []ifaceBound {
	var out []ifaceBound
	tt := c.r.Types
	for _, cc := range c.constraints[min(from, len(c.constraints)):] {
		arg, resolved := TypeID(0), false
		for _, con := range c.r.typeParam(cc.param).Constraints {
			if con.Kind != CIface || len(tt.Node(con.Type).Args) == 0 {
				continue
			}
			if !resolved {
				arg, resolved = c.vars.resolve(cc.arg), true
				if tt.ContainsVar(arg) || c.containsPoison(arg) {
					break
				}
			}
			iface := c.vars.resolve(tt.Subst(con.Type, cc.subst))
			if tt.ContainsVar(iface) {
				out = append(out, ifaceBound{arg: arg, iface: iface, text: c.constraintText(con)})
			}
		}
	}
	return out
}

// bindWitnessSigs unifies each requirement of iface with the signature of arg's only method of that name.
// clash reports a signature that cannot be made equal; why explains a requirement that fixed nothing.
func (c *checker) bindWitnessSigs(arg, iface TypeID) (why string, clash bool) {
	tt := c.r.Types
	subst := c.r.ifaceInstSubst(iface, arg)
	for _, req := range c.r.iface(tt.Node(iface).Ent).Reqs {
		rinfo := c.r.Fn(req)
		name := c.r.Entities[req].Name
		set := c.r.memberSet(arg, name)
		if set == 0 {
			continue
		}
		var cands []EntityID
		for _, m := range c.r.Overloads[set].Members {
			if c.r.memberApplies(arg, m) && c.r.Fn(m).Recv == rinfo.Recv {
				cands = append(cands, m)
			}
		}
		switch {
		case len(cands) == 0:
			why = "`" + name + "` on `" + c.r.TypeString(arg) + "` takes `" + recvText(c.r.Fn(c.r.Overloads[set].Members[0]).Recv) + "`, the requirement takes `" + recvText(rinfo.Recv) + "`"
			continue
		case len(cands) > 1:
			why = "`" + name + "` has several candidates on `" + c.r.TypeString(arg) + "`"
			continue
		case len(c.r.methodOwnParams(cands[0])) > 0:
			why = "`" + name + "` is generic on `" + c.r.TypeString(arg) + "`"
			continue
		}
		if !c.unifySigs(tt.Subst(rinfo.Sig, subst), c.r.memberSig(arg, cands[0])) {
			return "`" + name + "` of `" + c.r.TypeString(arg) + "` conflicts with the types already fixed", true
		}
	}
	return why, false
}

func (c *checker) unifySigs(want, got TypeID) bool {
	tt := c.r.Types
	wn, gn := tt.Node(want), tt.Node(got)
	if len(wn.Args) != len(gn.Args) {
		return false
	}
	for i, p := range wn.Args {
		if !c.vars.unifyIgnoringEscaping(tt.WithRefLifetime(p, 0), tt.WithRefLifetime(gn.Args[i], 0)) {
			return false
		}
	}
	return c.vars.unifyIgnoringEscaping(wn.Elem, gn.Elem)
}

// noteIfaceMisses names the bound on every variable it left unresolved.
func (c *checker) noteIfaceMisses(bounds []ifaceBound) {
	for _, o := range bounds {
		text := "explicit type arguments, since the bound `" + o.text + "` does not determine it"
		if o.why != "" {
			text += " (" + o.why + ")"
		}
		c.noteOpenVars(o.iface, text)
	}
}

func (c *checker) noteOpenVars(t TypeID, text string) {
	t = c.vars.resolve(t)
	if !c.r.Types.ContainsVar(t) {
		return
	}
	n := c.r.Types.Node(t)
	if n.Kind == KVar {
		if _, has := c.vars.notes[n.Var]; !has {
			c.vars.note(t, text)
		}
		return
	}
	for _, a := range n.Args {
		c.noteOpenVars(a, text)
	}
	c.noteOpenVars(n.Elem, text)
}
