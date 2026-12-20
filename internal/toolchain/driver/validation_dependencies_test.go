package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/module"
)

func TestValidationDependenciesStayOutsideCandidate(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "mod.kg", manifest("example.com/lib", ""))
	writeFile(t, root, "lib.kg", []byte("pub fn value() -> Int { 42 }\n"))
	writeFile(t, root, "mod.lock.kg", []byte("invalid candidate lock\n"))
	writeFile(t, root, "mod.local.kg", []byte("invalid local metadata\n"))
	if err := os.Mkdir(filepath.Join(root, "vendor"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "vendor/"+module.VendorFileName, []byte("invalid vendor metadata\n"))
	lock := filepath.Join(t.TempDir(), module.LockName)
	state := module.EmptyLockState(module.LockKindModule)
	state.Inputs = module.LockInputsDigest(module.LockResolverOrderedV1, [][]byte{manifest("example.com/lib", "")}, nil)
	if err := module.WriteLockStateFile(lock, state); err != nil {
		t.Fatal(err)
	}
	deps, err := driver.ReadValidationDependencies(root, lock, testCompiler())
	if err != nil {
		t.Fatal(err)
	}
	opts := driver.LoadOptions{Compiler: testCompiler(), Validation: deps}
	m, err := driver.LoadModule(root, opts)
	if err != nil {
		t.Fatal(err)
	}
	res, err := driver.Check(m)
	if err != nil || res.HasErrors() {
		t.Fatalf("check: %v %s", err, res.Render())
	}
	if _, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()}); err == nil {
		t.Fatal("normal load ignored invalid metadata")
	}
	if _, err := driver.ReadValidationDependencies(root, filepath.Join(root, module.LockName), testCompiler()); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("internal lock: %v", err)
	}
	writeFile(t, root, "mod.kg", manifest("example.com/changed", ""))
	if _, err := driver.LoadModule(root, opts); err == nil || !strings.Contains(err.Error(), "different candidate") {
		t.Fatalf("stale context: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, module.LockName)); err != nil || string(data) != "invalid candidate lock\n" {
		t.Fatalf("candidate lock changed: %q %v", data, err)
	}
}
