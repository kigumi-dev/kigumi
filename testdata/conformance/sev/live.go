package main

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

var liveFiles = map[string]string{
	"report.bin":        "80169ba54ebcf69234f8820133f986659249e094d1d5e566b64487bd12643555",
	"report2.bin":       "1510bf45cc1d031cccfb643ba45eda2fa53397ebed97eb88336327e7324b552d",
	"report2-nonce.bin": "e728c53b5d8ed99b29cafb57a814ed07e43ade3f7921fb37f68ab0f77f09d03d",
	"ark.pem":           "8c109952166431ffad8cb9a3d54f3d20ffbbb58164f0d54be3457bf0ece9e0d8",
	"ask.pem":           "8da3a65af1cb7cb90a21fac78431a2431a9ee7811f48c36569c53fb80ad31fee",
	"vcek.pem":          "af1368a87dbdbd9cdcc865c1e2002c16aeab3d63ffdab6de8d5b552ed8891f75",
	"vcek-old-tcb.der":  "40f98914dc5e5eedfa25e65fcc738ebe60726bb0014a20c30fe024bb6dd16d3a",
}

func readLive(dir, name string) []byte {
	data := must(os.ReadFile(filepath.Join(dir, name)))
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != liveFiles[name] {
		panic(fmt.Sprintf("%s does not match its recorded SHA-256", name))
	}
	return data
}

var liveNow = time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)

func certificate(dir, name string) *x509.Certificate {
	block, _ := pem.Decode(readLive(dir, name))
	if block == nil {
		panic("no PEM block in " + name)
	}
	return must(x509.ParseCertificate(block.Bytes))
}

func bigEndian(le []byte) *big.Int {
	be := make([]byte, len(le))
	for i := range le {
		be[i] = le[len(le)-1-i]
	}
	return new(big.Int).SetBytes(be)
}

// checkLive is the oracle: crypto/x509 must accept the chain and crypto/ecdsa
// the report signature before any vector expects success.
func checkLive(ark, ask, vcek *x509.Certificate, raw []byte) {
	for _, pair := range [][2]*x509.Certificate{{ark, ark}, {ask, ark}, {vcek, ask}} {
		if err := pair[0].CheckSignatureFrom(pair[1]); err != nil {
			panic(err)
		}
	}
	digest := sha512.Sum384(raw[:reportSigned])
	r := bigEndian(raw[0x2a0 : 0x2a0+scalarWireBytes])
	s := bigEndian(raw[0x2e8 : 0x2e8+scalarWireBytes])
	if !ecdsa.Verify(vcek.PublicKey.(*ecdsa.PublicKey), digest[:], r, s) {
		panic("live report signature does not verify")
	}
}

func liveSuite(dir string) suite {
	ark := certificate(dir, "ark.pem")
	ask := certificate(dir, "ask.pem")
	vcek := certificate(dir, "vcek.pem")
	first := readLive(dir, "report.bin")
	second := readLive(dir, "report2.bin")
	checkLive(ark, ask, vcek, first)
	checkLive(ark, ask, vcek, second)
	h := hex.EncodeToString
	chain := h(append(append([]byte(nil), vcek.Raw...), ask.Raw...))
	anchor := h(ark.Raw)
	nonce := make([]byte, 64)
	copy(nonce, "kigumi-snp-attestation-2026-11-14")
	nonce2 := readLive(dir, "report2-nonce.bin")
	now := liveNow.UnixMilli()
	measurement := h(first[0x90:0xc0])
	key := sha512.Sum384(must(vcek.PublicKey.(*ecdsa.PublicKey).Bytes()))
	chained := "ok key=" + h(key[:])
	ok := "ok status=certified-report-key v5 vmpl=0"
	live := func(id, expected string, raw []byte, nonce []byte, options ...string) vector {
		return vector{ID: id, Op: "verify-live", Expected: expected, Hex: h(raw), Hex2: chain, Hex3: anchor, Nonce: h(nonce), Measurement: measurement, Now: now, Options: options}
	}
	chainOf := func(id, expected, chain, anchor string, now int64) vector {
		return vector{ID: id, Op: "verify-chain", Expected: expected, Hex: chain, Hex2: anchor, Hex3: h(first), Now: now}
	}
	oldVcek := must(x509.ParseCertificate(readLive(dir, "vcek-old-tcb.der")))
	if err := oldVcek.CheckSignatureFrom(ask); err != nil {
		panic(err)
	}
	oldChain := h(append(append([]byte(nil), oldVcek.Raw...), ask.Raw...))
	tamperedVcek := flip(vcek.Raw, len(vcek.Raw)-1)
	return suite{
		Primitive: "snp-live",
		Source:    "Two SEV-SNP reports read through Linux configfs-tsm in a guest on an AMD EPYC 7513 (Milan) host, SEV-SNP firmware API 1.58 build 2, on 2026-11-14; report.bin binds REPORT_DATA to \"kigumi-snp-attestation-2026-11-14\" and report2.bin to report2-nonce.bin; ARK, ASK and VCEK fetched from AMD KDS for that chip and TCB; snpguest 0.11.0 and OpenSSL verified chain and signatures at capture time, and live.go checks them again with crypto/x509 and crypto/ecdsa (files and SHA-256 in live.go). vcek-old-tcb.der is the VCEK AMD KDS issued on 2026-11-23 for the same chip at the older TCB blSPL=3 teeSPL=0 snpSPL=8 ucodeSPL=115, which must not endorse report.bin (REPORTED_TCB bl=4 tee=0 snp=30 ucode=223). std/tee/sev verifies the chain to the pinned ARK and the report under the VCEK it returns",
		Vectors: []vector{
			chainOf("chain-valid", chained, chain, anchor, now),
			chainOf("chain-wrong-anchor", "error:bad-certificate-chain", chain, h(ask.Raw), now),
			chainOf("chain-expired", "error:bad-certificate-chain", chain, anchor, time.Date(2034, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()),
			chainOf("chain-leaf-only", "error:bad-certificate-chain", h(vcek.Raw), anchor, now),
			chainOf("chain-reversed", "error:bad-certificate-chain", h(append(append([]byte(nil), ask.Raw...), vcek.Raw...)), anchor, now),
			chainOf("chain-tampered-leaf", "error:bad-certificate-chain", h(append(tamperedVcek, ask.Raw...)), anchor, now),
			live("report-valid", ok, first, nonce, "allow-smt"),
			live("report2-valid", ok, second, nonce2, "allow-smt"),
			live("report-smt-refused", "error:policy-rejected", first, nonce),
			live("report-wrong-nonce", "error:policy-rejected", first, nonce2, "allow-smt"),
			live("report-tampered", "error:snp-forged", flip(first, 0x90), nonce, "allow-smt"),
			chainOf("chain-old-tcb-vcek", "error:vcek-mismatch", oldChain, anchor, now),
		},
	}
}
