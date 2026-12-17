package vm_test

import (
	"testing"

	"kigumi/internal/backend/vm"
	mirbuild "kigumi/internal/compiler/mir/build"
)

const sha256Source = `
import hex from std/encoding/hex
import sha256 from std/crypto/sha256
print hex.encode(sha256.sum(b"abc"))
`

const abcDigest = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad\n"

func TestSha256RunsOnVMWithoutTheInstructionPath(t *testing.T) {
	t.Parallel()
	res := checkSource(t, sha256Source)
	if res.HasErrors() {
		t.Fatalf("check errors:\n%s", res.Render())
	}
	if ok, why := vm.Supports(mirbuild.Program(res)); !ok {
		t.Fatalf("the VM does not support a sha256 program: %s", why)
	}
	for _, noAccel := range []bool{false, true} {
		stdout, stderr, code := buildAndRun(t, sha256Source, vm.Options{NoAccel: noAccel})
		if code != 0 || stdout != abcDigest {
			t.Errorf("NoAccel=%v: exit %d, stdout %q, stderr %q", noAccel, code, stdout, stderr)
		}
	}
}
