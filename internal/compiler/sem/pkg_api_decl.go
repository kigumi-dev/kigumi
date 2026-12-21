package sem

import (
	"fmt"
	"strings"
)

func (r *Result) apiTypeKey(t TypeID) string { return string(r.TypeKey(t)) }

func (r *Result) apiDecl(id EntityID) (APIDecl, bool) {
	e := &r.Entities[id]
	d := APIDecl{Name: r.apiName(id), Kind: e.Kind.String(), Vis: r.apiVis(e.Vis)}
	switch e.Kind {
	case EntType:
		r.apiType(&d, id)
	case EntAlias:
		d.Sig = r.apiTypeKey(e.Type)
		d.Generics = r.apiParams(r.aliasParamList(id))
	case EntInterface:
		r.apiInterface(&d, id)
	case EntFn:
		if r.Entities[e.Parent].Kind == EntInterface {
			return d, false
		}
		r.apiFn(&d, id)
	case EntConst:
		d.Sig = r.apiTypeKey(e.Type)
		if v, ok := r.ConstValueOf(id); ok {
			d.Value = fmt.Sprintf("%v", v)
		}
	case EntStatic:
		st := r.Static(id)
		d.Sig = r.apiTypeKey(e.Type)
		d.Abi, d.LinkName, d.Section = st.Abi, st.LinkName, st.Section
		d.Layout = fmt.Sprintf("mut=%v", st.Mut)
	case EntContextKey:
		d.Sig = r.apiTypeKey(e.Type)
	case EntImport:
		if e.Flags&EfReexport == 0 {
			return d, false
		}
		d.Target = r.apiName(e.Target)
	default:
		return d, false
	}
	return d, true
}

func (r *Result) apiName(id EntityID) string {
	if id == 0 {
		return ""
	}
	e := &r.Entities[id]
	name := e.Name
	if e.Kind == EntFn {
		if owner := r.Fn(id).Owner; owner != 0 {
			name = r.Entities[owner].Name + "." + name
		}
	}
	if e.Kind == EntPackage {
		return name
	}
	return r.Packages[e.Pkg].Path + "." + name
}

func (r *Result) apiVis(v Visibility) string {
	if v.Level == VisIn || v.Level == VisSuper {
		return v.Level.String() + ":" + r.Packages[v.Scope].Path
	}
	return v.Level.String()
}

func (r *Result) aliasParamList(id EntityID) []EntityID { return r.aliasParams[id] }

func (r *Result) apiParams(ids []EntityID) []string {
	var out []string
	for _, p := range ids {
		var sb strings.Builder
		sb.WriteString(r.Entities[p].Name)
		info := r.typeParam(p)
		switch {
		case info.IsLifetime:
			sb.WriteString(":lifetime")
		case info.IsConst:
			sb.WriteString(":const " + r.apiTypeKey(info.ConstType))
		}
		for _, c := range info.Constraints {
			fmt.Fprintf(&sb, " %d:%s", c.Kind, r.apiTypeKey(c.Type))
		}
		out = append(out, sb.String())
	}
	return out
}

func (r *Result) apiInterface(d *APIDecl, id EntityID) {
	info := r.iface(id)
	d.Generics = r.apiParams(info.Params)
	d.Layout = fmt.Sprintf("objectSafe=%d derivable=%v", info.ObjectSafe, info.Derivable)
	for _, req := range info.Reqs {
		fn := r.Fn(req)
		sig := fmt.Sprintf("%s %s recv=%d %s poly=%v", r.Entities[req].Name, r.apiTypeKey(fn.Sig), fn.Recv, effectBits(fn.Declared), fn.EffectPoly)
		for _, p := range fn.Params {
			pe := &r.Entities[p]
			sig += fmt.Sprintf(" p:%s %s %d%s", pe.Name, r.apiTypeKey(pe.Type), pe.Flags&(EfMut|EfMove|EfEscaping|EfVariadic), r.defaultFingerprint(p))
		}
		if len(fn.TypeParams) > 0 {
			sig += " t:" + strings.Join(r.apiParams(fn.TypeParams), ",")
		}
		d.Reqs = append(d.Reqs, sig)
	}
}

func effectBits(e Effects) string {
	var parts []string
	for _, f := range []struct {
		bit  Effects
		name string
	}{{EffPure, "pure"}, {EffNoalloc, "noalloc"}, {EffAsync, "async"}, {EffUnsafe, "unsafe"}} {
		if e&f.bit != 0 {
			parts = append(parts, f.name)
		}
	}
	return strings.Join(parts, ",")
}
