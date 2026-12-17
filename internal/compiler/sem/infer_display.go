package sem

// requestDisplay asks for the derived `display` of t when `std/fmt` is loaded, so
// `p.display()` works without a generic bound; the first pass reports nothing.
func (c *checker) requestDisplay(t TypeID) bool {
	pkg, ok := c.r.pathIndex["std/fmt"]
	if !ok {
		return false
	}
	b, ok := c.r.Scopes[c.r.Packages[pkg].Scope].Names["Display"]
	if !ok || b.Ent == 0 {
		return false
	}
	return c.r.requestDerive(t, c.r.Types.Iface(b.Ent, nil))
}

func (c *checker) importsFmt() bool {
	for i := range c.r.Entities {
		e := &c.r.Entities[i]
		if c.isDisplayImport(e) {
			return true
		}
	}
	return false
}

func (c *checker) interpolationMethodHelp(args []any) string {
	if len(args) > 0 {
		if t, ok := args[0].(TypeID); ok {
			t = c.readThrough(c.vars.resolve(t))
			if t == TyString || t == TyChar || t == TyBool || c.r.Types.IsNumeric(t) {
				return "interpolate a built-in value as `\"${value}\"`"
			}
		}
	}
	return ""
}

func (c *checker) displayMissingHelp(args []any) string {
	if help := c.interpolationMethodHelp(args); help != "" {
		return "`std/fmt` derives `display` for records and enums only; " + help
	}
	if !c.importsFmt() {
		return "a type gets a derived `display` once `std/fmt` is imported: `import fmt from std/fmt`"
	}
	return "`std/fmt` is imported, but this type has no derivable `display`; define `fn Type.display(self) -> String` or print it with `debug`"
}

func (c *checker) noteDerivedDisplayUse(m EntityID) {
	if c.r.Entities[m].Name != "display" || !c.r.Files[c.r.Entities[m].File].Tree.File.Generated {
		return
	}
	for i := range c.r.Entities {
		e := &c.r.Entities[i]
		if c.isDisplayImport(e) {
			e.Flags |= EfUsed
		}
	}
}

// displayHelp names the step that works for t: its own `display`, else `debug`.
func (c *checker) displayHelp(t TypeID) string {
	if c.memberSetHere(t, "display") != 0 {
		return "call `.display()`"
	}
	return ""
}

func (c *checker) isDisplayImport(e *Entity) bool {
	if e.Kind != EntImport || e.File != c.f || e.Target == 0 {
		return false
	}
	target := c.r.Entities[e.Target]
	return c.r.Packages[target.Pkg].Path == "std/fmt" &&
		(target.Kind == EntPackage || target.Kind == EntInterface && target.Name == "Display")
}
