package sem

import "kigumi/internal/compiler/syntax"

// constraintCheck: subst lets a sibling-parameter
// constraint check against this call's actual types, not KParam.
type constraintCheck struct {
	node  syntax.NodeID
	param EntityID
	arg   TypeID
	subst map[EntityID]TypeID
	value bool
	held  *valueInstData
	site  EntityID
}

func (c *checker) deferConstraints(n syntax.NodeID, params []EntityID, inst []TypeID, subst map[EntityID]TypeID) {
	site := c.fn
	if len(c.lambdas) > 0 {
		site = c.lambdas[len(c.lambdas)-1].ent
	}
	for i, p := range params {
		if i < len(inst) && len(c.r.typeParam(p).Constraints) > 0 {
			c.constraints = append(c.constraints, constraintCheck{n, p, inst[i], subst, false, nil, site})
		}
	}
}

// checkConstraints settles before resolveWitnesses so a directly-constrained
// parameter's failure is recorded once here, not again at its witness site.
func (c *checker) checkConstraints() {
	pending := c.constraints
	c.constraints = nil
	for _, cc := range pending {
		arg := c.vars.resolve(cc.arg)
		if c.r.Types.ContainsVar(arg) {
			c.constraints = append(c.constraints, cc)
			continue
		}
		if c.containsPoison(arg) {
			continue
		}
		for _, con := range c.r.typeParam(cc.param).Constraints {
			con.Type = c.vars.resolve(c.r.Types.Subst(con.Type, cc.subst))
			if con.Kind == CIface {
				if name := c.r.deriveIface(con.Type); name == "Encode" || name == "Decode" {
					if fld, bad := c.r.jsonNestedOptionArg(arg, name); bad {
						c.errAt(cc.node, cJSONNestedOption, arg, name, c.r.Entities[fld].Name)
						c.markUnsatisfied(cc.node, arg, con.Type)
						continue
					}
				}
			}
			if con.Kind == CIface && c.r.isErrorIface(con.Type) {
				c.r.thread.errorArgs = append(c.r.thread.errorArgs, errorArg{c.f, cc.node, arg, con.Type})
			}
			if isFnKind(con.Kind) && c.rejectFnValueBound(cc.node, arg, con) {
				continue
			}
			if c.deferThread(cc, arg, con) {
				continue
			}
			if con.Kind == CIface {
				c.noteWitnessSites(cc.node, arg, con.Type)
			}
			if why := c.unsatisfied(arg, con); why != "" {
				c.errAt(cc.node, cConstraintUnsatisfied, c.typeArgLabel(arg), c.constraintText(con), why)
				if con.Kind == CIface {
					c.markUnsatisfied(cc.node, arg, con.Type)
				}
			} else if cc.value && isFnKind(con.Kind) {
				c.valueErasure(cc, arg, con.Type)
			} else if cc.value && con.Kind == CIface {
				c.valueIfaceChecks = append(c.valueIfaceChecks, valueIfaceCheck{cc, arg, con.Type})
			}
		}
	}
	c.resolveWitnesses()
}

func (c *checker) containsPoison(t TypeID) bool {
	if t == TyPoison {
		return true
	}
	n := c.r.Types.Node(t)
	if n.Elem != 0 && c.containsPoison(n.Elem) {
		return true
	}
	for _, a := range n.Args {
		if c.containsPoison(a) {
			return true
		}
	}
	return false
}

func (c *checker) unsatisfied(arg TypeID, con Constraint) string {
	tt := c.r.Types
	switch con.Kind {
	case CIface:
		if tt.Kind(arg) == KParam {
			if c.paramHasIface(arg, con.Type) {
				return ""
			}
			return "add the constraint to `" + c.r.TypeString(arg) + "`"
		}
		if ok, marker := c.markerSatisfied(arg, tt.Node(con.Type).Ent); marker {
			if ok {
				return ""
			}
			if why := c.markerWhy(arg, con.Type); why != "" {
				return why
			}
			return "it cannot be derived"
		}
		res := c.r.conforms(arg, con.Type, c.pkg)
		if res.ok || c.r.requestDerive(arg, con.Type) {
			return ""
		}
		return res.missing
	case CCopy:
		if c.isCopyType(arg) {
			return ""
		}
		return "it is move-only"
	case CSend:
		if c.r.isSend(arg) {
			return ""
		}
		return c.r.closureThreadWhy(arg, false, crossing{strict: true})
	case CSync:
		if c.r.isSync(arg) {
			return ""
		}
		return c.r.closureThreadWhy(arg, true, crossing{strict: true})
	case CFn, CFnMut, CFnOnce:
		return c.fnUnsatisfied(arg, con)
	}
	return ""
}

func (c *checker) markerSatisfied(arg TypeID, iface EntityID) (ok, marker bool) {
	if iface == 0 {
		return false, false
	}
	switch iface {
	case c.r.langItem(0, 0, "Eq"):
		return c.r.hasEq(arg), true
	case c.r.langItem(0, 0, "Hash"):
		return c.r.hasHash(arg), true
	case c.r.langItem(0, 0, "Ord"):
		return c.r.hasOrd(arg), true
	}
	return false, false
}

func (c *checker) paramHasIface(arg, iface TypeID) bool {
	return c.r.paramHasIface(arg, iface)
}

func (r *Result) paramHasIface(arg, iface TypeID) bool {
	n := r.Types.Node(arg)
	if n.Kind != KParam {
		return false
	}
	for _, con := range r.typeParam(n.Ent).Constraints {
		if con.Kind == CIface && con.Type == iface {
			return true
		}
	}
	return false
}

func (c *checker) constraintText(con Constraint) string {
	switch con.Kind {
	case CCopy:
		return "Copy"
	case CSend:
		return "Send"
	case CSync:
		return "Sync"
	case CFn:
		return "Fn[" + c.typeLabel(con.Type) + "]"
	case CFnMut:
		return "FnMut[" + c.typeLabel(con.Type) + "]"
	case CFnOnce:
		return "FnOnce[" + c.typeLabel(con.Type) + "]"
	}
	return c.typeLabel(con.Type)
}

func (c *checker) markerWhy(arg, iface TypeID) string {
	tt := c.r.Types
	if tt.Kind(arg) != KNamed {
		return ""
	}
	proto := c.r.Entities[tt.Node(iface).Ent].Name
	if set, ok := c.r.typeDecl(tt.Node(arg).Ent).Members[deriveMethods[proto]]; proto != "Ord" && !(ok && len(c.r.Overloads[set].Members) > 0) {
		return ""
	}
	if res := c.r.conforms(arg, iface, c.pkg); !res.ok {
		return res.missing
	}
	return ""
}
