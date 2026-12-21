package audit

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTestKind(t *testing.T) {
	for _, tc := range []struct {
		name string
		want string
	}{
		{"Test", "test"},
		{"Benchmark", "benchmark"},
		{"Fuzz", "fuzz"},
		{"TestFoo", "test"},
		{"Testfoo", ""},
		{"Tests", ""},
		{"Helper", ""},
	} {
		if got := testKind(tc.name); got != tc.want {
			t.Errorf("testKind(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestCountGoTestsCountsSkipCallsFromAST(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := `package pkg

import "testing"

func TestA(t *testing.T) {
	t.Skip ("spaced")
	t.Skipf("%s", "formatted")
	// t.Skip("comment")
	/* t.Skip("block") */
	_ = "t.Skip("
	_ = ` + "`.Skip(`" + `
}
`
	if err := os.WriteFile(filepath.Join(root, "pkg", "a_test.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := CountGoTests(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("CountGoTests returned %d packages, want 1", len(got))
	}
	if got[0].Tests != 1 || got[0].SkipSites != 2 {
		t.Fatalf("CountGoTests = %+v, want tests=1 skipSites=2", got[0])
	}
}
