package driver_test

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

var sevPlatform = &teePlatform{
	name:     "sev",
	dir:      "sev",
	imports:  []string{"sev from std/tee/sev", "tee from std/tee", "hex from std/encoding/hex", "sha512 from std/crypto/sha512"},
	prelude:  sevPrelude,
	validate: validateSevVector,
	emit:     emitSevVector,
}

func TestSevConformance(t *testing.T) {
	runTeeConformance(t, sevPlatform)
}

func TestSevFixtureGeneration(t *testing.T) {
	cmd := exec.Command("go", "run", "./testdata/conformance/sev", "--check")
	cmd.Dir = "../../.."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate --check: %v\n%s", err, out)
	}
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

fn entry(key: Bytes, digest: Bytes, signature: Bytes) -> Bytes {
    let mut out = Array.empty[u8]()
    for part in Array.of(key, digest, signature) {
        for byte in part {
            out.push(byte)
        }
    }
    Bytes.fromArray(&out)
}

fn tableVerifier(signed: Bytes) -> tee.SignatureVerifier {
    tee.SignatureVerifier.of((algorithm, key, message, signature) => {
        let wanted = entry(key, sha512.sum384(message), signature)
        let mut known = false
        let mut at: usize = 0
        for at + wanted.len() <= signed.len() {
            if signed.slice(at, at + wanted.len()) is Some(item) && item.equals(&wanted) {
                known = true
            }
            at = at + wanted.len()
        }
        let checked: Result[Bool, String] = Ok(algorithm is tee.SignatureAlgorithm.EcdsaP384Sha384 && known)
        checked
    })
}
`

func validateSevVector(v *teeVector) error {
	switch v.Op {
	case "idblock":
		if v.Hex == "" || v.Hex2 == "" {
			return fmt.Errorf("needs an ID block and an ID auth block")
		}
	case "verify":
		if v.Hex == "" || v.Hex2 == "" || v.Hex3 == "" || v.ReportKey == "" || len(v.Signatures) == 0 {
			return fmt.Errorf("needs a report, an ID block, an ID auth block, a report key and signed triples")
		}
	default:
		return fmt.Errorf("unsupported operation %q", v.Op)
	}
	return nil
}

func emitSevVector(b *strings.Builder, v teeVector, idx int, _ func(string) string) {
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
	case "verify":
		var signed strings.Builder
		for _, sig := range v.Signatures {
			signed.WriteString(sig.Key + sig.Digest + sig.Signature)
		}
		emit(fmt.Sprintf(`match sev.parseReport(%s) {
        Ok(report) -> {
            let mut policy = sev.Policy.production(%s, %s, %s, report.reportData, report.measurement)
            policy.verifier = Some(tableVerifier(%s))
            match sev.verify(%s, &policy) {
                Ok(r) -> "ok status=${r.status.name()} v${r.claims.version} vmpl=${r.claims.vmpl}"
                Err(err) -> "error:${err.code.name()}"
            }
        }
        Err(err) -> "error:${sevCode(err)}"
    }`, hexArg(v.Hex), hexArg(v.ReportKey), hexArg(v.Hex2), hexArg(v.Hex3), hexArg(signed.String()), hexArg(v.Hex)))
	}
}
