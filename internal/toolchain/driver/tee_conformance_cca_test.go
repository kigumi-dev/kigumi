package driver_test

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

var ccaPlatform = &teePlatform{
	name:     "cca",
	dir:      "cca",
	imports:  []string{"cca from std/tee/cca", "hex from std/encoding/hex"},
	prelude:  ccaPrelude,
	validate: validateCcaVector,
	emit:     emitCcaVector,
	shards:   2,
}

func TestCcaConformance(t *testing.T) {
	runTeeConformance(t, ccaPlatform)
}

func TestCcaFixtureGeneration(t *testing.T) {
	t.Parallel()
	cmd := exec.Command("go", "run", "./testdata/conformance/cca", "--check")
	cmd.Dir = "../../.."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate --check: %v\n%s", err, out)
	}
}

const ccaPrelude = `
fn b(text: String) -> Bytes {
    hex.decode(text).expect("vector hex")
}

fn p(flag: Bool) -> String {
    if flag { "true" } else { "false" }
}

fn ccaCode(err: cca.Error) -> String {
    match err {
        cca.Error.Truncated(_) -> "truncated"
        cca.Error.BadSize(_, _) -> "bad-size"
        cca.Error.UnsupportedVersion(_) -> "unsupported-version"
        cca.Error.UnsupportedAlgorithm(_) -> "unsupported-algorithm"
        cca.Error.Malformed(_) -> "malformed"
        cca.Error.Unsupported(_) -> "unsupported"
        cca.Error.Forged(_) -> "forged"
        cca.Error.PolicyFailure(_) -> "policy"
    }
}

fn platformKey() -> cca.CoseKey {
    cca.parseCoseKey(b("a40102200121582053c5a47b0f3273d7333320d3dc363b241a99928781b9d8827d9660a01dcdf9e92258208024c87efd5c1388f0a6c3d274467f4824d89218ce12550c298f6a9b393efe20")).expect("platform key")
}

fn wrongPlatformKey() -> cca.CoseKey {
    cca.parseCoseKey(b("a4010220012158206b17d1f2e12c4247f8bce6e563a440f277037d812deb33a0f4a13945d898c2962258204fe342e2fe1a7f9b8ee7eb4a7c0f9e162bce33576b315ececbb6406837bf51f5")).expect("wrong platform key")
}

fn openPolicy() -> cca.Policy {
    cca.Policy {
        platformKey: platformKey()
        nonce: None
        initialMeasurement: None
        extensibleMeasurements: None
        allowLfa: true
        requirePrivateMec: false
    }
}

fn ccaDigest(claims: &cca.TokenClaims) -> String {
    match cca.claimsPublicKeyDigest(claims) {
        Some(value) -> hex.encode(value)
        None -> "none"
    }
}
`

func validateCcaVector(v *teeVector) error {
	switch v.Op {
	case "cca-token", "cca-collection", "cca-collection-binding", "attest-cca",
		"attest-cca-reject-platform", "attest-cca-reject-realm", "attest-cca-no-platform":
		if v.Hex == "" {
			return fmt.Errorf("needs a CCA token or collection")
		}
	case "attest-cca-separated":
		if v.Hex == "" || v.Hex2 == "" {
			return fmt.Errorf("needs a realm token and a platform token")
		}
	default:
		return fmt.Errorf("unsupported operation %q", v.Op)
	}
	return nil
}

func emitCcaVector(b *strings.Builder, v teeVector, idx int, _ func(string) string) {
	hexArg, emit := teeEmitters(b, idx)
	switch v.Op {
	case "cca-token":
		emit(fmt.Sprintf(`match cca.Token.parse(%s) {
        Ok(token) -> match cca.checkClaimsProfile(&token.claims) {
            Ok(_) -> match cca.verifyToken(&token) {
                Ok(_) -> "ok alg=${token.claims.hashAlgorithm.name()} rim=${hex.encode(token.claims.initialMeasurement)} rem0=${hex.encode(token.claims.extensibleMeasurements[0])} mec=${token.claims.mecPolicy} lfa=${token.claims.lfaPolicy || 9} digest=${ccaDigest(&token.claims)}"
                Err(err) -> "error:${ccaCode(err)}"
            }
            Err(err) -> "error:${ccaCode(err)}"
        }
        Err(err) -> "error:${ccaCode(err)}"
    }`, hexArg(v.Hex)))
	case "cca-collection":
		emit(fmt.Sprintf(`match cca.Collection.parse(%s) {
        Ok(collection) -> "ok platform=${p(collection.platform is Some(_))} rim=${hex.encode(collection.realm.claims.initialMeasurement)} binding=${ccaDigest(&collection.realm.claims)}"
        Err(err) -> "error:${ccaCode(err)}"
    }`, hexArg(v.Hex)))
	case "cca-collection-binding":
		emit(fmt.Sprintf(`match cca.Collection.parse(%s) {
        Ok(collection) -> match cca.verifyToken(&collection.realm) {
            Ok(_) -> match collection.platform {
                Some(platform) -> match cca.verifyCoseSign1(&platform.cose, &platformKey()) {
                    Ok(_) -> match cca.verifyCollectionBinding(&collection) {
                        Ok(_) -> "ok binding=${ccaDigest(&collection.realm.claims)}"
                        Err(err) -> "error:${ccaCode(err)}"
                    }
                    Err(err) -> "error:${ccaCode(err)}"
                }
                None -> "error:unsupported"
            }
            Err(err) -> "error:${ccaCode(err)}"
        }
        Err(err) -> "error:${ccaCode(err)}"
    }`, hexArg(v.Hex)))
	case "attest-cca", "attest-cca-reject-platform", "attest-cca-reject-realm",
		"attest-cca-no-platform", "attest-cca-separated":
		nonceLine := ""
		if v.Nonce != "" {
			nonceLine += fmt.Sprintf("    if %q != \"\" { policy.nonce = Some(b(%q)) }\n", v.Nonce, v.Nonce)
		}
		rimLine := ""
		if v.Rim != "" {
			rimLine += fmt.Sprintf("    if %q != \"\" { policy.initialMeasurement = Some(b(%q)) }\n", v.Rim, v.Rim)
		}
		remLine := ""
		if len(v.Rems) > 0 {
			items := make([]string, 0, len(v.Rems))
			for _, h := range v.Rems {
				items = append(items, hexArg(h))
			}
			remLine = fmt.Sprintf("    policy.extensibleMeasurements = Some(Array.of(%s))\n", strings.Join(items, ", "))
		}
		keyLine := ""
		if v.Op == "attest-cca-reject-platform" {
			keyLine = "    policy.platformKey = wrongPlatformKey()\n"
		}
		if v.ReportKey != "" {
			keyLine = fmt.Sprintf("    policy.platformKey = cca.parseCoseKey(%s).expect(\"platform key\")\n", hexArg(v.ReportKey))
		}
		evidence := "cca.verify(" + hexArg(v.Hex) + ", &policy)"
		if v.Op == "attest-cca-separated" {
			evidence = "cca.verifyEvidence(&cca.Evidence { realm: " + hexArg(v.Hex) + ", platform: Some(" + hexArg(v.Hex2) + ") }, &policy)"
		}
		if v.Op == "attest-cca-no-platform" {
			evidence = "cca.verifyEvidence(&cca.Evidence { realm: " + hexArg(v.Hex) + ", platform: None }, &policy)"
		}
		emit(fmt.Sprintf(`{
    let mut policy = openPolicy()
%s%s%s%s    match %s {
        Ok(r) -> "ok rim=${hex.encode(r.claims.initialMeasurement)} rem0=${hex.encode(r.claims.extensibleMeasurements[0])} mec=${r.claims.mecPolicy}"
        Err(err) -> "error:${err.code.name()}"
    }
}`, keyLine, nonceLine, rimLine, remLine, evidence))
	}
}
