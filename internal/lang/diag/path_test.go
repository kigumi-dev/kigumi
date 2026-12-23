package diag_test

import (
	"testing"

	"kigumi/internal/lang/diag"
)

func TestShortPath(t *testing.T) {
	diag.UsePathRoots("/work/app", "/home/u")
	defer diag.UsePathRoots("", "")
	cases := map[string]string{
		"mod.kg":                   "mod.kg",
		"/work/app/src/main.kg:12": "src/main.kg:12",
		"/home/u/lib/x.kg":         "~/lib/x.kg",
		"/opt/other/lib.kg":        "…/other/lib.kg",
		"/work/app":                ".",
	}
	for in, want := range cases {
		if got := diag.ShortPath(in); got != want {
			t.Errorf("ShortPath(%q) = %q, want %q", in, got, want)
		}
	}
}
