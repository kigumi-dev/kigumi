package sem

import "testing"

func TestCallbackWalkCoversEveryTypeKind(t *testing.T) {
	t.Parallel()
	for k := TypeKind(0); k < typeKindCount; k++ {
		stepOf(k)
	}
}
