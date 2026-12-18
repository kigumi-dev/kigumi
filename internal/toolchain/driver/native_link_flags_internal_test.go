package driver

import (
	"reflect"
	"testing"

	"kigumi/internal/toolchain/module"
)

func TestNativeDeclaredLinkArguments(t *testing.T) {
	m := &Module{Links: []module.Link{{Framework: "Cocoa", FrameworkSearch: "/SDK With Space/Frameworks"}, {Rpath: "$ORIGIN/lib with space"}}}
	want := []string{"-F/SDK With Space/Frameworks", "-framework", "Cocoa", "-Xlinker", "-rpath", "-Xlinker", "$ORIGIN/lib with space"}
	if got := m.nativeLinkFlags(); !reflect.DeepEqual(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
}
