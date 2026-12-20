package schema

import (
	"math"
	"math/big"
	"testing"

	"kigumi/internal/compiler/sem"
)

func TestDigestFallbackIsDeterministic(t *testing.T) {
	decl := func() *Declaration {
		return &Declaration{
			ID:   "main#type:Point",
			Name: "Point",
			Metadata: []Metadata{{
				Name: "m",
				Args: []any{math.NaN(), math.Inf(1), "text"},
			}},
			Fields: []*Member{{ID: "main#type:Point.x", Name: "x", Type: &TypeRef{Kind: TRPrim, Prim: "Int"}}},
		}
	}
	a, b := decl(), decl()
	if digest(a) != digest(b) {
		t.Fatalf("digest fallback depends on allocation: %s != %s", digest(a), digest(b))
	}
	c := decl()
	c.Name = "Other"
	if digest(a) == digest(c) {
		t.Fatal("digest fallback ignored a declaration change")
	}
}

func TestMetadataRecordLiteral(t *testing.T) {
	v := metadataValue(sem.Literal{Kind: sem.LitRecord, Fields: []sem.Literal{
		{Kind: sem.LitInt, Int: new(big.Int).SetUint64(9007199254740993)},
		{Kind: sem.LitBytes, Str: "\x00\xff"},
	}})
	if v.Kind != "record" || len(v.Fields) != 2 || v.Fields[0].Value != "9007199254740993" || v.Fields[1].Kind != "bytes" || v.Fields[1].Value != "00ff" {
		t.Fatalf("record fields lost: %+v", v)
	}
}
