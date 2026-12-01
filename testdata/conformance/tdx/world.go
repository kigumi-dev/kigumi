package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509/pkix"
	"time"
)

// Common names carry the phrase Intel QVL requires of each role.
const (
	rootName   = "Kigumi Fixture SGX Root CA"
	caName     = "Kigumi Fixture SGX PCK Platform CA"
	pckName    = "Kigumi Fixture SGX PCK Certificate"
	signerName = "Kigumi Fixture SGX TCB Signing"
)

var (
	verifyAt     = date(2025, time.June, 1)
	issuedAt     = date(2025, time.May, 25)
	nextUpdate   = date(2025, time.June, 24)
	crlThis      = date(2025, time.May, 30)
	crlNext      = date(2025, time.June, 29)
	fixtureFmspc = decode("00a06f000000")
	fixturePce   = decode("0000")
	platformSgx  = svns(4, 4, 3, 3, 4, 1, 0, 3)
	moduleSigner = sum384("kigumi TDX fixture module signer")
)

type world struct {
	root, otherRoot, ca, signer, pck, p384Pck *authority
	attest                                    *ecdsa.PrivateKey
}

func newWorld() *world {
	w := &world{attest: fixedKey("attestation", elliptic.P256())}
	w.root = issue(certSpec{serial: 1, name: rootName, key: "root", ca: true, pathLen: 1, notBefore: date(2020, 1, 1), notAfter: date(2049, 12, 31)}, nil)
	w.otherRoot = issue(certSpec{serial: 1, name: rootName, key: "other root", ca: true, pathLen: 1, notBefore: date(2020, 1, 1), notAfter: date(2049, 12, 31)}, nil)
	w.ca = issue(certSpec{serial: 2, name: caName, key: "pck ca", ca: true, pathLen: 0, notBefore: date(2020, 1, 1), notAfter: date(2040, 1, 1)}, w.root)
	w.signer = issue(certSpec{serial: 3, name: signerName, key: "tcb signer", notBefore: date(2024, 1, 1), notAfter: date(2030, 1, 1)}, w.root)
	extension := []pkix.Extension{{Id: oidSgxExtension, Value: sgxExtension(platformSgx, 13, fixtureFmspc, fixturePce)}}
	w.pck = issue(certSpec{serial: 100, name: pckName, key: "pck", notBefore: date(2024, 1, 1), notAfter: date(2031, 1, 1), extra: extension}, w.ca)
	w.p384Pck = issue(certSpec{serial: 101, name: pckName, key: "p384 pck", notBefore: date(2024, 1, 1), notAfter: date(2031, 1, 1), extra: extension, curve: elliptic.P384()}, w.ca)
	return w
}

func (w *world) chain(leaf *authority) []byte {
	return append(append(pemCert(leaf.der), pemCert(w.ca.der)...), pemCert(w.root.der)...)
}

func svns(values ...byte) [16]byte {
	var out [16]byte
	copy(out[:], values)
	return out
}

func teeTcbSvn(values ...byte) []byte {
	out := svns(values...)
	return out[:]
}

// The levels share the PCK certificate's SGX TCB, so QVL's TDX tie-break orders
// them; they are listed out of that order.
func fixtureLevels() []level {
	d, old := date(2025, time.February, 12), date(2024, time.August, 14)
	return []level{
		{sgx: platformSgx, pceSvn: 13, tdx: svns(2, 1, 3), status: "Revoked", date: date(2022, 3, 9), advisories: []string{"INTEL-SA-00837"}},
		{sgx: platformSgx, pceSvn: 13, tdx: svns(4, 1, 5), status: "OutOfDate", date: old, advisories: []string{"INTEL-SA-01036"}},
		{sgx: platformSgx, pceSvn: 13, tdx: svns(3, 0, 6), status: "UpToDate", date: d},
		{sgx: platformSgx, pceSvn: 13, tdx: svns(4, 1, 6), status: "UpToDate", date: d},
	}
}

// TDX_01 is signed by `moduleSigner`, the TDX 1.0 `tdxModule` by zeros, so a
// verifier that reads the wrong one refuses one of the two quotes.
func fixtureModules() (tdxModuleJSON, []tdxModuleIdentityJSON) {
	module := tdxModuleJSON{Mrsigner: upperHex(make([]byte, 48)), Attributes: "0000000000000000", AttributesMask: "FFFFFFFFFFFFFFFF"}
	identity := tdxModuleIdentityJSON{ID: "TDX_01", tdxModuleJSON: tdxModuleJSON{Mrsigner: upperHex(moduleSigner), Attributes: "0000000000000000", AttributesMask: "FFFFFFFFFFFFFFFF"},
		TcbLevels: identityLevels([]identityLevel{
			{isvSvn: 1, status: "Revoked", date: date(2023, 2, 15), advisories: []string{"INTEL-SA-00960"}},
			{isvSvn: 4, status: "UpToDate", date: date(2025, time.February, 12)},
			{isvSvn: 2, status: "OutOfDate", date: date(2024, time.March, 13), advisories: []string{"INTEL-SA-01099"}},
		})}
	other := tdxModuleIdentityJSON{ID: "tdx_03", tdxModuleJSON: identity.tdxModuleJSON,
		TcbLevels: identityLevels([]identityLevel{{isvSvn: 3, status: "UpToDate", date: date(2025, time.February, 12)}})}
	return module, []tdxModuleIdentityJSON{identity, other}
}

func tdxTcbInfo(fmspc []byte, issued, next time.Time, evaluation int) tcbInfoJSON {
	return tdxTcbInfoWith(fmspc, issued, next, evaluation, nil)
}

func tdxTcbInfoWith(fmspc []byte, issued, next time.Time, evaluation int, extra []identityLevel) tcbInfoJSON {
	module, identities := fixtureModules()
	identities[0].TcbLevels = append(identityLevels(extra), identities[0].TcbLevels...)
	return tcbInfoJSON{
		ID: "TDX", Version: 3, IssueDate: issued.Format(pcsTime), NextUpdate: next.Format(pcsTime),
		Fmspc: upperHex(fmspc), PceID: upperHex(fixturePce), TcbEvaluationDataNumber: evaluation,
		TdxModule: &module, TdxModuleIdentities: identities, TcbLevels: tcbLevels(fixtureLevels(), true),
	}
}

func qeIdentity(id string, evaluation int) qeIdentityJSON {
	return qeIdentityJSON{
		ID: id, Version: 2, IssueDate: issuedAt.Format(pcsTime), NextUpdate: nextUpdate.Format(pcsTime), TcbEvaluationDataNumber: evaluation,
		Miscselect: "00000000", MiscselectMask: "FFFFFFFF", Attributes: "11000000000000000000000000000000",
		AttributesMask: "FBFFFFFFFFFFFFFF0000000000000000", Mrsigner: upperHex(tdQeMrSigner), IsvProdID: 2,
		TcbLevels: identityLevels([]identityLevel{
			{isvSvn: 2, status: "OutOfDate", date: date(2024, time.May, 15), advisories: []string{"INTEL-SA-01111"}},
			{isvSvn: 4, status: "UpToDate", date: date(2025, time.February, 12)},
		}),
	}
}
