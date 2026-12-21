//go:build unix

package shell

import (
	"os"
	"testing"
)

// withoutPath runs fn with PATH removed from the environment, restoring it
// afterwards; execvp then searches its built-in default path.
func withoutPath(t *testing.T, fn func()) {
	t.Helper()
	old, had := os.LookupEnv("PATH")
	if err := os.Unsetenv("PATH"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if had {
			os.Setenv("PATH", old)
		} else {
			os.Unsetenv("PATH")
		}
	}()
	fn()
}

// TestRunFindsProgramWithUnsetPath pins execvp's fallback: with no PATH in the
// environment native still finds the program in /bin:/usr/bin, so the VM must
// not report ENOENT for a command execvp would run.
func TestRunFindsProgramWithUnsetPath(t *testing.T) {
	withoutPath(t, func() {
		if got, ok := defaultPathProgram("true", false); !ok {
			t.Fatalf("defaultPathProgram(true) did not resolve with PATH unset")
		} else if _, err := os.Stat(got); err != nil {
			t.Fatalf("defaultPathProgram(true) = %q: %v", got, err)
		}
		stdout, stderr, statuses, err := RunWithPath(&Plan{Stages: []Stage{{Argv: []string{"true"}}}}, t.TempDir(), false, nil)
		if err != nil {
			t.Fatalf("run true with PATH unset: %v", err)
		}
		if len(statuses) != 1 || statuses[0] != 0 {
			t.Fatalf("statuses = %v, want [0] (stdout %q, stderr %q)", statuses, stdout, stderr)
		}
	})
}

// TestDefaultPathOnlyAppliesWhenPathUnset keeps the other half of execvp's
// rule: a PATH that is set, even to the empty string, is the whole search
// list, so the default path must not be consulted.
func TestDefaultPathOnlyAppliesWhenPathUnset(t *testing.T) {
	t.Setenv("PATH", "")
	if got, ok := defaultPathProgram("true", true); ok {
		t.Fatalf("defaultPathProgram(true) = %q with PATH set to empty", got)
	}
}
