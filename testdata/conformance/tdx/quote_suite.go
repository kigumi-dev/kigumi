package main

import (
	"bytes"
	"encoding/hex"
	"fmt"
)

// The quote's TCB is the TDX 1.5 platform the verify suite calls up to date.
func baseSpec(w *world) quoteSpec {
	return quoteSpec{
		teeTcbSvn: teeTcbSvn(4, 1, 6), mrSignerSeam: moduleSigner, tdAttrs: septVeDisable,
		qeSvn: 4, chain: w.chain(w.pck), pck: w.pck.key,
	}
}

func (w *world) quote(edit func(*quoteSpec)) []byte {
	spec := baseSpec(w)
	if edit != nil {
		edit(&spec)
	}
	return tdQuote(w.attest, spec)
}

func flipped(data []byte, at int) []byte {
	out := append([]byte(nil), data...)
	out[at] ^= 1
	return out
}

func quoteSuite(w *world, log []byte) suite {
	h := hex.EncodeToString
	valid := w.quote(nil)
	badLog := flipped(log, 47)
	ok := fmt.Sprintf("ok mrtd=%x debug=false rtmr0=%x", mrTd, rtmrs[0])
	file := suite{Primitive: "tdx-quote", Blobs: blobs{},
		Source: "Deterministic local v4 quotes (generate.go): fixed P-256 attestation and PCK keys, a local PCK chain, and QE REPORTDATA = SHA-256(attestation key || QE auth data) || zero[32] as Intel TDQE (confidential-computing.tee.dcap 8474f10b ae/tdqe/quoting_enclave_tdqe.cpp) writes it"}
	add := func(id, op string, quote []byte, expected string) *vector {
		file.Vectors = append(file.Vectors, vector{ID: id, Op: op, Expected: expected, Quote: blobs(file.Blobs).name(id, quote)})
		return &file.Vectors[len(file.Vectors)-1]
	}
	add("valid", "tdx-quote", valid, ok)
	add("forged-report", "tdx-quote", flipped(valid, quoteHeaderSize+136), "error:signature-invalid")
	add("bad-version", "tdx-quote", flipped(valid, 0), "error:unsupported-version")
	add("bad-tee-type", "tdx-quote", flipped(valid, 4), "error:bad-tee-type")
	add("truncated", "tdx-quote", valid[:len(valid)-1], "error:bad-length")
	add("trailing", "tdx-quote", append(append([]byte(nil), valid...), 0), "error:bad-length")
	add("qe-valid", "tdx-quote-qe", valid, "ok")
	add("qe-forged", "tdx-quote-qe", w.quote(func(s *quoteSpec) { s.forgeQe = true }), "error:signature-invalid")
	add("qe-separate-hashes", "tdx-quote-qe", w.quote(func(s *quoteSpec) { s.binding = separateHashes }), "error:qe-report-mismatch")
	add("qe-nonzero-tail", "tdx-quote-qe", w.quote(func(s *quoteSpec) { s.binding = nonZeroTail }), "error:qe-report-mismatch")
	add("qe-pck-leaf-p384", "tdx-quote-qe", w.quote(func(s *quoteSpec) { s.chain = w.chain(w.p384Pck) }), "error:unsupported-algorithm")
	add("qe-chain-empty", "tdx-quote-qe", w.quote(func(s *quoteSpec) { s.chain = nil }), "error:bad-pck-chain")
	add("qe-chain-not-pem", "tdx-quote-qe", w.quote(func(s *quoteSpec) { s.chain = w.pck.der }), "error:bad-pck-chain")
	signatureOnly := "ok status=signature-only debug=false"
	add("attest-valid", "attest-quote", valid, signatureOnly).MrTd = h(mrTd)
	add("attest-wrong-mrtd", "attest-quote", valid, "error:policy-rejected").MrTd = h(sum384("other"))
	add("attest-with-log", "attest-quote-log", valid, "ok status=signature-only").Log = h(log)
	add("attest-rtmr-ok", "attest-quote-rtmr", valid, "ok").Rtmrs = []string{h(rtmrs[0])}
	add("attest-rtmr-bad", "attest-quote-rtmr", valid, "error:policy-rejected").Rtmrs = []string{h(sum384("rtmr"))}
	add("attest-with-bad-log", "attest-quote-log", valid, "error:event-log-mismatch").Log = h(badLog)
	add("signature-only-vendor-not-intel", "attest-quote", w.quote(func(s *quoteSpec) { s.vendor = bytes.Repeat([]byte{0xab}, 16) }), "error:policy-rejected").MrTd = h(mrTd)
	add("signature-only-ignores-qe", "attest-quote", w.quote(func(s *quoteSpec) { s.binding = separateHashes }), signatureOnly).MrTd = h(mrTd)
	add("bytes-valid", "attest-bytes", valid, "ok authenticated=true debug=false").MrTd = h(mrTd)
	add("bytes-bad-version", "attest-bytes", flipped(valid, 0), "error:evidence-invalid")
	add("production-without-collateral", "attest-production", valid, "error:missing-collateral")
	add("production-signature-only", "attest-production", valid, "ok status=signature-only debug=false").Accept = "signature-only"
	return file
}
