package driver_test

import (
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

func TestLoadedSiblingDeclarationGuidance(t *testing.T) {
	other := "windows"
	if runtime.GOOS == other {
		other = "linux"
	}
	for _, tc := range []struct {
		name      string
		files     map[string]string
		test      bool
		duplicate bool
	}{
		{"duplicate", map[string]string{"main.kg": "fn main() {}", "other.kg": "fn main() {}"}, false, true},
		{"ordinary_files", map[string]string{"main.kg": "fn main() { helper() }", "other.kg": "fn helper() {}"}, false, false},
		{"test_excluded", map[string]string{"main.kg": "fn main() {}", "other_test.kg": "fn main() {}"}, false, false},
		{"test_loaded", map[string]string{"main.kg": "fn main() {}", "other_test.kg": "fn main() {}"}, true, true},
		{"platform_excluded", map[string]string{"main.kg": "fn main() {}", "other_" + other + ".kg": "fn main() {}"}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := moduleOf(t, "loadedfiles", tc.files, driver.LoadOptions{Entry: "main.kg", Test: tc.test})
			res, err := driver.CheckOnly(m)
			if err != nil {
				t.Fatal(err)
			}
			out := res.Render()
			if tc.duplicate {
				for _, want := range []string{"error[E249]", "previous declaration in another loaded file", "files loaded for package", "separate directories", "main.kg:", "other"} {
					if !strings.Contains(out, want) {
						t.Errorf("missing %q:\n%s", want, out)
					}
				}
			} else if res.HasErrors() || strings.Contains(out, "files loaded for package") {
				t.Fatalf("valid or excluded sibling must not get a collision diagnostic:\n%s", out)
			}
		})
	}
}
