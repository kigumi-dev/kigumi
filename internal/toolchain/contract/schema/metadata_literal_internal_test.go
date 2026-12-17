package schema

import (
	"math/big"
	"testing"

	"kigumi/internal/compiler/sem"
)

func TestMetadataRecordLiteral(t *testing.T) {
	v := metadataValue(sem.Literal{Kind: sem.LitRecord, Fields: []sem.Literal{
		{Kind: sem.LitInt, Int: new(big.Int).SetUint64(9007199254740993)},
		{Kind: sem.LitBytes, Str: "\x00\xff"},
	}})
	if v.Kind != "record" || len(v.Fields) != 2 || v.Fields[0].Value != "9007199254740993" || v.Fields[1].Kind != "bytes" || v.Fields[1].Value != "00ff" {
		t.Fatalf("record fields lost: %+v", v)
	}
}
