package driver_test

import (
	"fmt"
	"os/exec"
	"slices"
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
	shards:   4,
}

func TestSevConformance(t *testing.T) {
	runTeeConformance(t, sevPlatform)
}

func TestSevFixtureGeneration(t *testing.T) {
	t.Parallel()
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

fn verdict(result: Result[sev.VerificationResult, sev.VerifyError]) -> String {
    match result {
        Ok(r) -> "ok status=${r.status.name()} v${r.claims.version} vmpl=${r.claims.vmpl}"
        Err(err) -> "error:${err.code.name()}"
    }
}

fn withoutIdBlock(policy: &mut sev.Policy) {
    policy.idBlock = None
    policy.idAuth = None
    policy.requireIdBlock = false
}
`

func validateSevVector(v *teeVector) error {
	switch v.Op {
	case "idblock":
		if v.Hex == "" || v.Hex2 == "" {
			return fmt.Errorf("needs an ID block and an ID auth block")
		}
	case "verify":
		if v.Hex == "" || v.ReportKey == "" {
			return fmt.Errorf("needs a report and a report key")
		}
		if !slices.Contains(v.Options, "no-id-block") && (v.Hex2 == "" || v.Hex3 == "") {
			return fmt.Errorf("needs an ID block and an ID auth block unless no-id-block is set")
		}
	case "verify-chain":
		if v.Hex == "" || v.Hex2 == "" || v.Hex3 == "" || v.Now == 0 {
			return fmt.Errorf("needs a chain, an anchor, a report and a time")
		}
	case "verify-live":
		if v.Hex == "" || v.Hex2 == "" || v.Hex3 == "" || v.Nonce == "" || v.Measurement == "" || v.Now == 0 {
			return fmt.Errorf("needs a report, a chain, an anchor, a nonce, a measurement and a time")
		}
	case "verify-reuse":
		if v.Hex == "" || v.Hex2 == "" || v.Hex3 == "" || v.Report2 == "" || v.Now == 0 {
			return fmt.Errorf("needs a verified report, a chain, an anchor, the report the chain is bound to and a time")
		}
	default:
		return fmt.Errorf("unsupported operation %q", v.Op)
	}
	for _, option := range v.Options {
		if option != "no-id-block" && option != "allow-debug" && option != "allow-smt" {
			return fmt.Errorf("unsupported option %q", option)
		}
	}
	return nil
}

// sevPolicyEdits applies the vector's options to the Kigumi `policy` value.
func sevPolicyEdits(v teeVector) string {
	var b strings.Builder
	if v.MinTcb != 0 {
		fmt.Fprintf(&b, "            policy.minimumTcb = Some(%d)\n", v.MinTcb)
	}
	for _, option := range v.Options {
		switch option {
		case "no-id-block":
			b.WriteString("            withoutIdBlock(&mut policy)\n")
		case "allow-debug":
			b.WriteString("            policy.allowDebug = true\n")
		case "allow-smt":
			b.WriteString("            policy.allowSmt = true\n")
		}
	}
	return b.String()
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
		block, auth := hexArg(v.Hex2), hexArg(v.Hex3)
		if v.Hex2 == "" {
			block, auth = "Bytes.zeros(0)", "Bytes.zeros(0)"
		}
		emit(fmt.Sprintf(`match sev.parseReport(%s) {
        Ok(report) -> {
            let mut policy = sev.Policy.production(%s, %s, %s, report.reportData, report.measurement)
%s            verdict(sev.verify(%s, &policy))
        }
        Err(err) -> "error:${sevCode(err)}"
    }`, hexArg(v.Hex), hexArg(v.ReportKey), block, auth, sevPolicyEdits(v), hexArg(v.Hex)))
	case "verify-chain":
		emit(fmt.Sprintf(`match sev.parseReport(%s) {
        Ok(report) -> match sev.verifyCertificateChain(%s, %s, &report, %d) {
            Ok(certified) -> "ok key=${hex.encode(sha512.sum384(certified.key()))}"
            Err(err) -> "error:${err.code.name()}"
        }
        Err(err) -> "error:${sevCode(err)}"
    }`, hexArg(v.Hex3), hexArg(v.Hex), hexArg(v.Hex2), v.Now))
	case "verify-live":
		emit(fmt.Sprintf(`match sev.parseReport(%s) {
        Ok(report) -> match sev.verifyCertificateChain(%s, %s, &report, %d) {
            Ok(certified) -> {
                let mut policy = sev.Policy.endorsed(certified, %s, %s)
%s                verdict(sev.verify(%s, &policy))
            }
            Err(err) -> "error:${err.code.name()}"
        }
        Err(err) -> "error:${sevCode(err)}"
    }`, hexArg(v.Hex), hexArg(v.Hex2), hexArg(v.Hex3), v.Now, hexArg(v.Nonce), hexArg(v.Measurement), indented(sevPolicyEdits(v)), hexArg(v.Hex)))
	case "verify-reuse":
		emit(fmt.Sprintf(`match sev.parseReport(%s) {
        Ok(bound) -> match sev.verifyCertificateChain(%s, %s, &bound, %d) {
            Ok(certified) -> match sev.parseReport(%s) {
                Ok(other) -> {
                    let mut policy = sev.Policy.endorsed(certified, other.reportData, other.measurement)
%s                    verdict(sev.verify(%s, &policy))
                }
                Err(err) -> "error:${sevCode(err)}"
            }
            Err(err) -> "error:${err.code.name()}"
        }
        Err(err) -> "error:${sevCode(err)}"
    }`, hexArg(v.Report2), hexArg(v.Hex2), hexArg(v.Hex3), v.Now, hexArg(v.Hex), indented(indented(sevPolicyEdits(v))), hexArg(v.Hex)))
	}
}

func indented(lines string) string {
	return strings.ReplaceAll(lines, "            ", "                ")
}
