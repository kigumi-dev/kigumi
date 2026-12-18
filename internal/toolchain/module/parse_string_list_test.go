package module

import (
	"testing"

	"kigumi/internal/lang/token"
)

func TestStringOnlyRecordsRejectArrays(t *testing.T) {
	t.Parallel()
	_, ds := ParseRecords(token.NewFile("mod.kg", []byte(`Module { name: ["example"] }`)), map[string][]string{"Module": {"name"}})
	if len(ds) == 0 {
		t.Fatal("string-only record accepted an array")
	}
}
