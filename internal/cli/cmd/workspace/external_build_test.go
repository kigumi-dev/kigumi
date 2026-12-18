package workspace_test

import (
	"fmt"
	"path/filepath"
	"testing"

	"kigumi/internal/cli/clitest"
)

func TestWorkspaceDriverUsesSharedExternalVersion(t *testing.T) {
	root, std := buildFixture(t)
	repo := clitest.Monorepo(t, t.TempDir())
	workspaceWrite(t, repo, "web/web.kg", "pub fn serve() -> Int { 2 }\n")
	clitest.Git(t, repo, "add", "web/web.kg")
	clitest.Git(t, repo, "commit", "-q", "-m", "update web")
	clitest.Git(t, repo, "tag", "web/v0.4.0")
	require := func(version string) string {
		return fmt.Sprintf("Require { name: \"github.com/kigumilang/exp/web\", version: %q, url: %q }\n", version, "file://"+repo)
	}
	workspaceWrite(t, root, "app/mod.kg", string(clitest.Manifest("example.com/app", require("v0.3.0"))))
	workspaceWrite(t, root, "lib/mod.kg", string(clitest.Manifest("example.com/lib", require("v0.4.0"))))
	workspaceWrite(t, root, "app/main.kg", "import {serve} from github.com/kigumilang/exp/web\nprint \"${serve()}\"\n")
	workspaceOK(t, "workspace", "get", "-C", root)
	out := workspaceOK(t, "--std", std, "--workspace", filepath.Join(root, "workspace.kg"), "run", "--member", "app", ".")
	if out != "2\n" {
		t.Fatalf("driver reselected only app's older request: %s", out)
	}
}
