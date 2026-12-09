package driver_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	opdef "kigumi/internal/compiler/mir/ops"
	buildconfig "kigumi/internal/toolchain/config"
)

const packedReadsSrc = `import secret from std/secret
import x25519 from std/crypto/x25519

let k = secret.SecretBuffer.fromBytes(Bytes.fill(7, 32))
let pk = x25519.publicKey(&k) || Bytes.zeros(0)
let a = secret.SecretBuffer.fromBytes(Bytes.fill(7, 32))
let named = secret.SecretBuffer.fromString("hunter2")
let b = secret.SecretBuffer.fromBytes(Bytes.fill(7, 32))
let eq = unsafe { a.ctEq(&b).declassify() }
let same = unsafe { a.ctEqPublic(&Bytes.fill(7, 32)).declassify() }
print "${pk.len()} ${named.len()} ${eq} ${same} ${unsafe { a.wordLE(0).declassify() }} ${unsafe { a.byteAt(1).declassify() }}"
`

func irFunction(t *testing.T, ir, sym string) string {
	t.Helper()
	loc := regexp.MustCompile(`(?m)^define [^@\n]*@"` + regexp.QuoteMeta(sym) + `"\(`).FindStringIndex(ir)
	if loc == nil {
		t.Fatalf("no definition of %s in the IR", sym)
	}
	end := strings.Index(ir[loc[0]:], "\n}\n")
	return ir[loc[0] : loc[0]+end]
}

// TestSecretBytesAreReadPacked: a boxed u8 points into the runtime's small-int table, so reading one loads from an
// address that is the secret byte; the secret readers must load packed bytes at public addresses instead.
func TestSecretBytesAreReadPacked(t *testing.T) {
	t.Parallel()
	ir := irFor(t, buildconfig.HostTarget(), packedReadsSrc)
	for _, sym := range []string{"std/crypto/x25519.ladder", "std/crypto/x25519.clampedScalar", "std/crypto/x25519.scalarMultBytes", "std/secret.unitAt", "std/secret.SecretBuffer.byteAt", "std/secret.SecretBuffer.wordLE"} {
		body := irFunction(t, ir, sym)
		for _, boxed := range []string{"@rt_index(", "@rt_int_val(", "@rt_at(", `@"kg.box.`} {
			if strings.Contains(body, boxed) {
				t.Errorf("%s reads through %s:\n%s", sym, boxed, body)
			}
		}
	}
	id, ok := opdef.StdOpIdOf("SECRET_EQ_BYTES")
	if !ok {
		t.Fatal("no SECRET_EQ_BYTES op")
	}
	for _, sym := range []string{"std/secret.ctEqUnits", "std/secret.ctEqUnitsPublic"} {
		if body := irFunction(t, ir, sym); !strings.Contains(body, fmt.Sprintf("@rt_std_id(i32 %d,", id)) {
			t.Errorf("%s does not compare through SECRET_EQ_BYTES, which reads the packed bytes:\n%s", sym, body)
		}
	}
	toBytes, _ := opdef.StdOpIdOf("STRING_TO_BYTES")
	if body := irFunction(t, ir, "std/secret.SecretBuffer.fromString"); strings.Contains(body, fmt.Sprintf("@rt_std_id(i32 %d,", toBytes)) {
		t.Errorf("SecretBuffer.fromString goes through a Bytes copy it frees unerased:\n%s", body)
	}
}
