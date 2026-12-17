package schema

import (
	"encoding/hex"
	"strconv"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

// Schema identity follows the resolved function, not the source alias.
func MetadataOf(res *sem.Result, t *syntax.Tree, refs []sem.MetaRef) []Metadata {
	out := make([]Metadata, 0, len(refs))
	for _, m := range refs {
		item := Metadata{Name: dottedName(t, m.Node), Unresolved: m.Unresolved}
		if !m.Unresolved {
			if ref := declRefOf(res, m.Head); ref != nil {
				item.SchemaID = ref.ID
				item.CanonicalName = ref.Package + "." + ref.Name
			}
		}
		for i, lit := range m.Args {
			item.Args = append(item.Args, literalValue(lit))
			v := metadataValue(lit)
			if i < len(m.ArgTypes) {
				v.Type = typeRef(res, m.ArgTypes[i])
			}
			item.Arguments = append(item.Arguments, v)
		}
		out = append(out, item)
	}
	return out
}

func dottedName(t *syntax.Tree, item syntax.NodeID) string {
	return t.View(item).AsMetaItem().Path().Join(".")
}

func literalValue(lit sem.Literal) any {
	switch lit.Kind {
	case sem.LitInt:
		if lit.Int.IsInt64() {
			return lit.Int.Int64()
		}
		return lit.Int.String()
	case sem.LitFloat:
		f, _ := lit.Float.Float64()
		return f
	case sem.LitBool:
		return lit.Bool
	case sem.LitChar:
		return string(lit.Char)
	}
	return lit.Str
}

// schemaDeclOf reports a's SchemaDecl when it was declared `@schema`.
func schemaDeclOf(res *sem.Result, ent sem.EntityID) *SchemaDecl {
	info := res.TypeDecl(ent)
	if !info.Schema {
		return nil
	}
	return &SchemaDecl{Repeatable: info.SchemaRepeatable, Ordered: info.SchemaOrdered, Target: info.SchemaTarget}
}

func metadataValue(lit sem.Literal) MetadataValue {
	v := MetadataValue{}
	switch lit.Kind {
	case sem.LitInt:
		v.Kind, v.Value = "int", lit.Int.String()
	case sem.LitFloat:
		v.Kind, v.Value = "float", lit.Float.Text('g', -1)
	case sem.LitBool:
		v.Kind, v.Value = "bool", strconv.FormatBool(lit.Bool)
	case sem.LitChar:
		v.Kind, v.Value = "char", string(lit.Char)
	case sem.LitBytes:
		v.Kind, v.Value = "bytes", hex.EncodeToString([]byte(lit.Str))
	case sem.LitRecord:
		v.Kind = "record"
		for _, f := range lit.Fields {
			v.Fields = append(v.Fields, metadataValue(f))
		}
	default:
		v.Kind, v.Value = "string", lit.Str
	}
	return v
}
