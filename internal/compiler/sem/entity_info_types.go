package sem

import "kigumi/internal/compiler/syntax"

type ImplAssert struct {
	Iface TypeID
	Node  syntax.NodeID
}

type FieldInfo struct {
	Index    int
	Type     TypeID
	Metadata []MetaRef
	// Lifetime is the parameter entity a `&'a T` field's tag names, 0 for a
	// non-reference field (a bare, untagged `&T` field is
	// always an error, so there is no "reference but no lifetime" case).
	Lifetime EntityID
}

// Unresolved prevents consumers from applying invalid or unbound metadata.
type MetaRef struct {
	Head       EntityID
	Node       syntax.NodeID
	Args       []Literal
	ArgTypes   []TypeID
	Unresolved bool
}

type VariantInfo struct {
	Metadata []MetaRef
	Index    int
	Payload  []TypeID
	Names    []string
}
