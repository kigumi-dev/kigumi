package driver_test

import (
	"fmt"
	"strings"
	"testing"
)

var sevPlatform = &teePlatform{
	name:     "sev",
	dir:      "sev",
	imports:  []string{"sev from std/tee/sev", "hex from std/encoding/hex", "sha512 from std/crypto/sha512"},
	prelude:  sevPrelude,
	validate: validateSevVector,
	emit:     emitSevVector,
}

func TestSevConformance(t *testing.T) {
	runTeeConformance(t, sevPlatform)
}

const sevPrelude = `
fn b(text: String) -> Bytes {
    hex.decode(text).expect("vector hex")
}

fn sevCode(err: sev.Error) -> String {
    match err {
        sev.Error.Truncated(_) -> "truncated"
        sev.Error.BadSize(_, _) -> "bad-size"
        sev.Error.UnsupportedVersion(_) -> "unsupported-version"
        sev.Error.UnsupportedAlgorithm(_) -> "unsupported-algorithm"
        sev.Error.ReservedNonZero(_) -> "reserved-nonzero"
        sev.Error.Malformed(_) -> "malformed"
        sev.Error.Unsupported(_) -> "unsupported"
        sev.Error.Unsigned -> "unsigned"
        sev.Error.Forged(_) -> "forged"
    }
}
`

func validateSevVector(v *teeVector) error {
	switch v.Op {
	case "idblock":
		if v.Hex == "" || v.Hex2 == "" {
			return fmt.Errorf("needs an ID block and an ID auth block")
		}
	default:
		return fmt.Errorf("unsupported operation %q", v.Op)
	}
	return nil
}

func emitSevVector(b *strings.Builder, v teeVector, idx int) {
	hexArg, emit := teeEmitters(b, idx)
	switch v.Op {
	case "idblock":
		emit(fmt.Sprintf(`match sev.parseIdBlock(%s) {
        Ok(block) -> match sev.parseIdAuth(%s) {
            Ok(auth) -> {
                let author = match auth.authorKey {
                    Some(key) -> hex.encode(sha512.sum384(key.bytes()))
                    None -> "none"
                }
                "ok id=${hex.encode(sha512.sum384(auth.idKey.bytes()))} author=${author}"
            }
            Err(err) -> "error:${sevCode(err)}"
        }
        Err(err) -> "error:${sevCode(err)}"
    }`, hexArg(v.Hex), hexArg(v.Hex2)))
	}
}
