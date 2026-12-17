package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

func TestHandoffFutureReachingDefinitions(t *testing.T) {
	for _, tc := range []struct {
		name, call string
		bound      bool
	}{
		{"pinned branch", `{ let mut f = mobileBody(2); if true { f = pinned(2) } else { f = mobileBody(3) }; f }`, true},
		{"pinned opposite branch", `{ let mut f = mobileBody(2); if true { f = mobileBody(3) } else { f = pinned(2) }; f }`, true},
		{"overwritten pinned", `{ let mut f = pinned(2); f = mobileBody(3); f }`, false},
		{"mobile branches", `{ let mut f = mobileBody(2); if true { f = mobileBody(3) } else { f = mobileBody(4) }; f }`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := handoffDiagnostics(t, tc.call)
			if tc.bound {
				if strings.Count(got, "E1462") != 1 || !strings.Contains(got, "`Res`") {
					t.Fatalf("want one E1462 naming Res:\n%s", got)
				}
			} else if got != "" {
				t.Fatalf("migratable reaching definitions rejected:\n%s", got)
			}
		})
	}
}

func TestAwaitedFutureReachingDefinitions(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		bound      bool
	}{
		{"pinned branch", `let mut f = mobileBody(2); if flag { f = pinned(2) } else { f = mobileBody(3) }; await f`, true},
		{"overwritten pinned", `let mut f = pinned(2); f = mobileBody(3); await f`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := handoffModule(t, "choose(true)")
			source := "async fn choose(flag: Bool) -> Int { " + tc.body + " }\n"
			if err := os.WriteFile(filepath.Join(root, "choose.kg"), []byte(source), 0o644); err != nil {
				t.Fatal(err)
			}
			std, _ := filepath.Abs("../../../std")
			m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
			if err != nil {
				t.Fatal(err)
			}
			a, err := driver.Analyze(m)
			if err != nil {
				t.Fatal(err)
			}
			got := a.Res.Render()
			if tc.bound {
				if strings.Count(got, "E1462") != 1 || !strings.Contains(got, "`Res`") {
					t.Fatalf("want E1462 naming Res:\n%s", got)
				}
			} else if got != "" {
				t.Fatalf("overwritten pinned future remained bound:\n%s", got)
			}
		})
	}
}
