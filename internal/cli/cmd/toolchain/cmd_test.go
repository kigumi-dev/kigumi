package toolchain_test

import (
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func TestToolchainCommandListAndSwitchLocal(t *testing.T) {
	t.Setenv("KIGUMI_TOOLCHAIN_HOME", t.TempDir())
	code, out, errOut := clitest.Execute(t, "toolchain", "list")
	if code != 0 || !strings.Contains(out, "current:") || !strings.Contains(out, "no installed toolchains") {
		t.Fatalf("toolchain list: exit %d stdout %q stderr %q", code, out, errOut)
	}
	code, out, errOut = clitest.Execute(t, "toolchain", "switch", "local")
	if code != 0 || !strings.Contains(out, "using kigumi local") {
		t.Fatalf("toolchain switch local: exit %d stdout %q stderr %q", code, out, errOut)
	}
	code, out, errOut = clitest.Execute(t, "toolchain", "switch", "auto")
	if code != 0 || !strings.Contains(out, "automatic toolchain selection") {
		t.Fatalf("toolchain switch auto: exit %d stdout %q stderr %q", code, out, errOut)
	}
	code, _, errOut = clitest.Execute(t, "toolchain", "update", "--offline")
	if code == 0 || !strings.Contains(errOut, "offline") || !strings.HasPrefix(errOut, "error: ") {
		t.Fatalf("toolchain update --offline: exit %d stderr %q", code, errOut)
	}
}
