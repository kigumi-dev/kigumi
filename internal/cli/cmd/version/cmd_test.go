package version_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/toolchain/sri"
	toolchain "kigumi/internal/toolchain/version"
)

func TestVersionJSONKeys(t *testing.T) {
	code, out, errOut := clitest.Execute(t, "version", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.HasSuffix(out, "}\n") || strings.Count(out, "\n") != 1 {
		t.Fatalf("want one JSON object and a trailing newline, got %q", out)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	keys := []string{"release", "commit", "commitTime", "dirty", "goVersion", "compat", "display"}
	last := -1
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			t.Errorf("missing key %q in %s", k, out)
		}
		i := bytes.Index([]byte(out), []byte(`"`+k+`"`))
		if i <= last {
			t.Errorf("key %q out of order in %s", k, out)
		}
		last = i
	}
	if m["compat"] != toolchain.Toolchain {
		t.Errorf("compat = %v, want %s", m["compat"], toolchain.Toolchain)
	}
	if m["release"] != toolchain.Release {
		t.Errorf("release = %v, want %s", m["release"], toolchain.Release)
	}
	if commit, ok := m["commit"].(string); !ok || commit == "" || (commit != "unknown" && !sri.ValidCommit(commit)) {
		t.Errorf("commit = %v, want a full SRI commit id or unknown", m["commit"])
	}
}

func TestVersionPlainPrintsDisplay(t *testing.T) {
	code, out, errOut := clitest.Execute(t, "version")
	if code != 0 || strings.TrimSpace(out) == "" {
		t.Fatalf("exit %d, out %q, err %q", code, out, errOut)
	}
	if !strings.HasPrefix(out, toolchain.Current().Label()) {
		t.Errorf("plain version %q does not start with the display form", out)
	}
}
