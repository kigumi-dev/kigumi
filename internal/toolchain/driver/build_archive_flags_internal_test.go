package driver

import (
	"reflect"
	"strings"
	"testing"
)

func TestSplitArchiveCFlagsConsumesSeparatedLinkerOperands(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		flags  []string
		comp   []string
		linked []string
	}{
		{"none", []string{"-Wall", "-O2", "-DX=1"}, []string{"-Wall", "-O2", "-DX=1"}, nil},
		{"joined", []string{"-lfoo", "-L/lib", "-Tlayout.ld", "-Wl,--gc-sections"}, nil, []string{"-lfoo", "-L/lib", "-Tlayout.ld", "-Wl,--gc-sections"}},
		{"separated", []string{"-Wall", "-l", "foo", "-L", "/lib", "-T", "layout.ld", "-O2"}, []string{"-Wall", "-O2"}, []string{"-l", "foo", "-L", "/lib", "-T", "layout.ld"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			comp, linked, err := splitArchiveCFlags(tc.flags)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(comp, tc.comp) || !reflect.DeepEqual(linked, tc.linked) {
				t.Fatalf("splitArchiveCFlags(%q) = %q, %q; want %q, %q", tc.flags, comp, linked, tc.comp, tc.linked)
			}
		})
	}
	for _, flag := range []string{"-l", "-L", "-T"} {
		if _, _, err := splitArchiveCFlags([]string{"-O2", flag}); err == nil || !strings.Contains(err.Error(), flag) {
			t.Errorf("splitArchiveCFlags with trailing %s: err = %v, want a missing-operand error", flag, err)
		}
	}
}
