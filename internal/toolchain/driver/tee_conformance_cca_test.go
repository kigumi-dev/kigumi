package driver_test

import (
	"fmt"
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
}

func TestCcaConformance(t *testing.T) {
	runTeeConformance(t, ccaPlatform)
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

fn verifyCode(err: cca.VerifyError) -> String {
    match err {
        cca.VerifyError.Cca(error) -> "cca-${ccaCode(error)}"
        cca.VerifyError.PolicyRejected(_) -> "policy"
        cca.VerifyError.NotVerifiable(_) -> "unsupported"
    }
}

fn verifyCcaEs256(algorithm: Int, key: &cca.CoseKey, signed: Bytes, signature: Bytes) -> Result[Bool, cca.Error] {
    cca.verifyEs256(algorithm, key, signed, signature)
}

fn rejectCcaEs256(algorithm: Int, key: &cca.CoseKey, signed: Bytes, signature: Bytes) -> Result[Bool, cca.Error] {
    let _ = algorithm
    let _ = key
    let _ = signed
    let _ = signature
    Ok(false)
}

fn acceptPlatform(algorithm: Int, signed: Bytes, signature: Bytes) -> Result[Bool, cca.Error] {
    Ok(algorithm == -7 && signed.len() > 0 && signature.len() == 64)
}

fn rejectPlatform(algorithm: Int, signed: Bytes, signature: Bytes) -> Result[Bool, cca.Error] {
    let _ = algorithm
    let _ = signed
    let _ = signature
    Ok(false)
}

fn ccaDigest(claims: &cca.Claims) -> String {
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

func emitCcaVector(b *strings.Builder, v teeVector, idx int) {
	hexArg, emit := teeEmitters(b, idx)
	switch v.Op {
	case "cca-token":
		emit(fmt.Sprintf(`match cca.Token.parse(%s) {
        Ok(token) -> match cca.checkClaimsProfile(&token.claims) {
            Ok(_) -> match cca.verifyToken(&token, verifyCcaEs256) {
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
        Ok(collection) -> match cca.verifyToken(&collection.realm, verifyCcaEs256) {
            Ok(_) -> match collection.platform {
                Some(platform) -> match cca.verifyCoseSign1Keyless(&platform.cose, acceptPlatform) {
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
		realmVerifier := "verifyCcaEs256"
		if v.Op == "attest-cca-reject-realm" {
			realmVerifier = "rejectCcaEs256"
		}
		platformVerifier := "acceptPlatform"
		if v.Op == "attest-cca-reject-platform" {
			platformVerifier = "rejectPlatform"
		}
		evidence := "cca.verifyCollection(" + hexArg(v.Hex) + ", &policy, " + realmVerifier + ", " + platformVerifier + ")"
		if v.Op == "attest-cca-separated" {
			evidence = "cca.verify(&cca.Evidence { realm: " + hexArg(v.Hex) + ", platform: Some(" + hexArg(v.Hex2) + ") }, &policy, " + realmVerifier + ", " + platformVerifier + ")"
		}
		if v.Op == "attest-cca-no-platform" {
			evidence = "cca.verify(&cca.Evidence { realm: " + hexArg(v.Hex) + ", platform: None }, &policy, " + realmVerifier + ", " + platformVerifier + ")"
		}
		emit(fmt.Sprintf(`{
    let mut policy = cca.Policy.open()
%s%s%s    match %s {
        Ok(claims) -> "ok rim=${hex.encode(claims.initialMeasurement)} rem0=${hex.encode(claims.extensibleMeasurements[0])} mec=${claims.mecPolicy}"
        Err(err) -> "error:${verifyCode(err)}"
    }
}`, nonceLine, rimLine, remLine, evidence))
	}
}
