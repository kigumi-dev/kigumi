package syntax

import (
	"testing"

	"kigumi/internal/lang/token"
)

func TestMetadataArgumentSchema(t *testing.T) {
	tr := Parse(token.NewFile("metadata.kg", []byte(`type R = { value Int { tag(value: "x"), other(...values) } }`)))
	if tr.HasErrors() {
		t.Fatal(tr.Dump())
	}
	by := schemaOf(t)
	for id := 1; id < len(tr.nodes); id++ {
		checkNode(tr, NodeID(id), by[tr.nodes[id].Kind], t.Errorf)
	}
}
