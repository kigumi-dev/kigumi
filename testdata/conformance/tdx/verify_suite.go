package main

import (
	"bytes"
	"encoding/hex"
	"strings"
	"time"
)

type collateralRef struct {
	TcbInfo    string `json:"tcbInfo,omitempty"`
	TcbChain   string `json:"tcbChain,omitempty"`
	QeIdentity string `json:"qeIdentity,omitempty"`
	QeChain    string `json:"qeChain,omitempty"`
	PckCrl     string `json:"pckCrl,omitempty"`
	RootCrl    string `json:"rootCrl,omitempty"`
}

func (c collateralRef) with(edit func(*collateralRef)) *collateralRef {
	edit(&c)
	return &c
}

type blobs map[string]string

func (b blobs) put(name string, value []byte) { b[name] = hex.EncodeToString(value) }

// name stores `value` once under the id of the first vector that uses it.
func (b blobs) name(id string, value []byte) string {
	encoded := hex.EncodeToString(value)
	for name, stored := range b {
		if stored == encoded && strings.HasPrefix(name, "quote-") {
			return name
		}
	}
	b["quote-"+id] = encoded
	return "quote-" + id
}

func verifyDocuments(w *world, b blobs) {
	tcb := tdxTcbInfo(fixtureFmspc, issuedAt, nextUpdate, 17)
	b.put("tcb", signedDocument("tcbInfo", tcb, w.signer.key, nil))
	b.put("tcb-other-fmspc", signedDocument("tcbInfo", tdxTcbInfo(decode("00a06f000001"), issuedAt, nextUpdate, 17), w.signer.key, nil))
	b.put("tcb-module-wide-svn", signedDocument("tcbInfo", tdxTcbInfoWith(fixtureFmspc, issuedAt, nextUpdate, 17,
		[]identityLevel{{isvSvn: 300, status: "UpToDate", date: date(2025, time.March, 12)}}), w.signer.key, nil))
	b.put("tcb-expired", signedDocument("tcbInfo", tdxTcbInfo(fixtureFmspc, date(2025, 4, 1), date(2025, 5, 1), 16), w.signer.key, nil))
	b.put("tcb-tampered", signedDocument("tcbInfo", tcb, w.signer.key, func(raw []byte) []byte {
		return bytes.Replace(raw, []byte(`"tcbStatus":"Revoked"`), []byte(`"tcbStatus":"UpToDate"`), 1)
	}))
	sgxDoc := tcb
	sgxDoc.ID, sgxDoc.TdxModule, sgxDoc.TdxModuleIdentities, sgxDoc.TcbLevels = "SGX", nil, nil, tcbLevels(fixtureLevels()[:1], false)
	b.put("tcb-sgx", signedDocument("tcbInfo", sgxDoc, w.signer.key, nil))
	noTdx := tcb
	noTdx.TcbLevels = tcbLevels(fixtureLevels(), false)
	b.put("tcb-no-tdx-components", signedDocument("tcbInfo", noTdx, w.signer.key, nil))
	noModule := tcb
	noModule.TdxModule = nil
	b.put("tcb-no-tdx-module", signedDocument("tcbInfo", noModule, w.signer.key, nil))
	b.put("qe", signedDocument("enclaveIdentity", qeIdentity("TD_QE", 17), w.signer.key, nil))
	b.put("qe-sgx", signedDocument("enclaveIdentity", qeIdentity("QE", 17), w.signer.key, nil))
	b.put("chain", append(pemCert(w.signer.der), pemCert(w.root.der)...))
	b.put("chain-foreign-root", append(pemCert(w.signer.der), pemCert(w.otherRoot.der)...))
	b.put("tcb-module-svn-out-of-range", signedDocument("tcbInfo", tdxTcbInfoWith(fixtureFmspc, issuedAt, nextUpdate, 17,
		[]identityLevel{{isvSvn: 70000, status: "UpToDate", date: date(2025, time.March, 12)}}), w.signer.key, nil))
	b.put("tcb-tdx-components-string", signedEdited("tcbInfo", tcb, w.signer.key, func(raw []byte) []byte {
		return bytes.Replace(raw, []byte(`"tdxtcbcomponents":[`), []byte(`"tdxtcbcomponents":"x","unused":[`), 1)
	}))
	b.put("pck-crl", crl(w.ca, crlThis, crlNext))
	b.put("pck-crl-revokes-leaf", crl(w.ca, crlThis, crlNext, w.pck))
	b.put("root-crl", crl(w.root, crlThis, crlNext))
}

// verifySuite drives tdx.verify with collateral: each quote differs from the
// up-to-date one in the field its vector names.
func verifySuite(w *world) suite {
	file := suite{Primitive: "tdx-verify", Blobs: blobs{},
		Source: "Anchored TDX verification against a synthetic Intel-shaped P-256 hierarchy (generate.go): TDX TCB Info v3 with tdxtcbcomponents, tdxModule and tdxModuleIdentities, a TD_QE identity, PCK and root CA CRLs; TCB level, TDX module and status rules per Intel QVL d12717e3 EvaluateTcb.cpp tdxEvaluateTCB and QuoteVerifier.cpp 4.1.2.5.12"}
	b := blobs(file.Blobs)
	verifyDocuments(w, b)
	anchors := hex.EncodeToString(pemCert(w.root.der))
	good := &collateralRef{TcbInfo: "tcb", TcbChain: "chain", QeIdentity: "qe", QeChain: "chain", PckCrl: "pck-crl", RootCrl: "root-crl"}
	add := func(id string, quote []byte, collateral *collateralRef, accept, expected string) *vector {
		file.Vectors = append(file.Vectors, vector{ID: id, Op: "tdx-verify", Quote: b.name(id, quote), Anchors: anchors, Now: verifyAt.UnixMilli(),
			ReportData: hex.EncodeToString(quoteNonce), MrTd: hex.EncodeToString(mrTd), Collateral: collateral, Accept: accept, Expected: expected})
		return &file.Vectors[len(file.Vectors)-1]
	}
	tee := func(svn ...byte) func(*quoteSpec) {
		return func(s *quoteSpec) { s.teeTcbSvn = teeTcbSvn(svn...) }
	}
	up := w.quote(nil)
	add("good", up, good, "", anchored("good", "up-to-date", "up-to-date", "TDX_01:up-to-date", "2025-02-12", ""))
	add("tdx-component-out-of-date", w.quote(tee(4, 1, 5)), good, "all", anchored("out-of-date", "out-of-date", "up-to-date", "TDX_01:up-to-date", "2024-08-14", "INTEL-SA-01036"))
	add("tdx-component-revoked", w.quote(tee(4, 1, 3)), good, "all", "error:tcb-revoked")
	add("tdx-component-below-every-level", w.quote(tee(4, 1, 2)), good, "all", "error:tcb-not-supported")
	add("module-out-of-date", w.quote(tee(2, 1, 6)), good, "all", anchored("out-of-date", "up-to-date", "up-to-date", "TDX_01:out-of-date", "2024-03-13", "INTEL-SA-01099"))
	add("module-revoked", w.quote(tee(1, 1, 6)), good, "all", "error:tcb-revoked")
	add("seam-svn-below-module-levels", w.quote(tee(0, 1, 6)), good, "all", "error:tcb-not-supported")
	add("module-identity-missing", w.quote(tee(4, 2, 6)), good, "all", "error:tdx-module-mismatch")
	add("module-identity-id-case", w.quote(tee(3, 3, 6)), good, "", anchored("good", "up-to-date", "up-to-date", "tdx_03:up-to-date", "2025-02-12", ""))
	add("module-signer-mismatch", w.quote(func(s *quoteSpec) { s.mrSignerSeam = make([]byte, 48) }), good, "all", "error:tdx-module-mismatch")
	add("seam-attributes-nonzero", w.quote(func(s *quoteSpec) { s.seamAttrs = 1 }), good, "all", "error:tdx-module-mismatch")
	tdx10 := func(s *quoteSpec) { s.teeTcbSvn, s.mrSignerSeam = teeTcbSvn(3, 0, 6), make([]byte, 48) }
	add("module-level-above-byte", up, good.with(func(c *collateralRef) { c.TcbInfo = "tcb-module-wide-svn" }), "", anchored("good", "up-to-date", "up-to-date", "TDX_01:up-to-date", "2025-02-12", ""))
	notIntel := func(s *quoteSpec) { s.vendor = bytes.Repeat([]byte{0xab}, 16) }
	add("vendor-not-intel", w.quote(notIntel), good, "all", "error:policy-rejected")
	add("vendor-not-intel-forged-quote", w.quote(func(s *quoteSpec) { notIntel(s); s.forgeQuote = true }), good, "all", "error:policy-rejected")
	add("tdx10-module", w.quote(tdx10), good, "", anchored("good", "up-to-date", "up-to-date", "none", "2025-02-12", ""))
	add("tdx10-module-signer", w.quote(func(s *quoteSpec) { tdx10(s); s.mrSignerSeam = moduleSigner }), good, "all", "error:tdx-module-mismatch")
	add("qe-out-of-date", w.quote(func(s *quoteSpec) { s.qeSvn = 3 }), good, "all", anchored("out-of-date", "up-to-date", "out-of-date", "TDX_01:up-to-date", "2024-05-15", "INTEL-SA-01111"))
	add("qe-not-supported", w.quote(func(s *quoteSpec) { s.qeSvn = 1 }), good, "all", "error:tcb-not-supported")
	add("default-rejects-out-of-date", w.quote(tee(4, 1, 5)), good, "", "error:status-rejected")
	add("wrong-anchor", up, good, "", "error:pck-chain-mismatch").Anchors = hex.EncodeToString(pemCert(w.otherRoot.der))
	add("pck-revoked", up, good.with(func(c *collateralRef) { c.PckCrl = "pck-crl-revokes-leaf" }), "", "error:certificate-revoked")
	add("tcb-info-expired", up, good.with(func(c *collateralRef) { c.TcbInfo = "tcb-expired" }), "", "error:collateral-expired")
	add("tcb-info-tampered", up, good.with(func(c *collateralRef) { c.TcbInfo = "tcb-tampered" }), "", "error:collateral-signature-invalid")
	add("fmspc-mismatch", up, good.with(func(c *collateralRef) { c.TcbInfo = "tcb-other-fmspc" }), "", "error:tcb-info-mismatch")
	add("sgx-tcb-info", up, good.with(func(c *collateralRef) { c.TcbInfo = "tcb-sgx" }), "", "error:tcb-info-mismatch")
	add("tcb-info-without-tdx-components", up, good.with(func(c *collateralRef) { c.TcbInfo = "tcb-no-tdx-components" }), "", "error:bad-tcb-info")
	add("tcb-chain-foreign-root", up, good.with(func(c *collateralRef) { c.TcbChain = "chain-foreign-root" }), "", "error:bad-signing-chain")
	add("module-svn-out-of-range", up, good.with(func(c *collateralRef) { c.TcbInfo = "tcb-module-svn-out-of-range" }), "", "error:bad-tcb-info")
	add("tdx-components-not-array", up, good.with(func(c *collateralRef) { c.TcbInfo = "tcb-tdx-components-string" }), "", "error:bad-tcb-info")
	add("pck-chain-foreign-root-appended", w.quote(func(s *quoteSpec) {
		s.chain = append(append(pemCert(w.pck.der), pemCert(w.ca.der)...), pemCert(w.otherRoot.der)...)
	}), good, "", "error:pck-chain-mismatch")
	add("tcb-info-without-tdx-module", up, good.with(func(c *collateralRef) { c.TcbInfo = "tcb-no-tdx-module" }), "", "error:bad-tcb-info")
	add("sgx-qe-identity", up, good.with(func(c *collateralRef) { c.QeIdentity = "qe-sgx" }), "", "error:qe-identity-mismatch")
	add("qe-separate-hashes", w.quote(func(s *quoteSpec) { s.binding = separateHashes }), good, "", "error:qe-report-mismatch")
	add("qe-forged", w.quote(func(s *quoteSpec) { s.forgeQe = true }), good, "", "error:signature-invalid")
	add("forged-quote", w.quote(func(s *quoteSpec) { s.forgeQuote = true }), good, "", "error:evidence-invalid")
	add("nonce-mismatch", up, good, "", "error:policy-rejected").ReportData = strings.Repeat("44", 64)
	add("minimum-evaluation", up, good, "", "error:policy-rejected").MinEvaluation = 18
	add("expired-pck", up, good, "", "error:bad-pck-chain").Now = date(2031, time.June, 1).UnixMilli()
	add("without-collateral", up, nil, "", "error:missing-collateral")
	return file
}

func anchored(tcb, platform, qe, module, day, advisories string) string {
	return "ok status=anchored tcb=" + tcb + " platform=" + platform + " qe=" + qe + " module=" + module + " date=" + day + "T00:00:00Z advisories=" + advisories
}
