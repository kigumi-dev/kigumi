package sem

import (
	"reflect"
	"testing"
)

// A new Result field must say whether a check copies it from the std unit or starts it fresh.
func TestResultFieldsClassified(t *testing.T) {
	rt := reflect.TypeOf(Result{})
	seen := map[string]bool{}
	for i := 0; i < rt.NumField(); i++ {
		name := rt.Field(i).Name
		seen[name] = true
		if _, ok := resultFieldClass[name]; !ok {
			t.Errorf("Result.%s has no class in resultFieldClass", name)
		}
	}
	for typ, fields := range sharedAfterUnit {
		for name := range fields {
			if _, ok := typ.FieldByName(name); !ok {
				t.Errorf("sharedAfterUnit lists %s.%s, which no longer exists", typ, name)
			}
		}
	}
	for name := range resultFieldClass {
		if !seen[name] {
			t.Errorf("resultFieldClass lists %s, which Result no longer has", name)
		}
	}
}
