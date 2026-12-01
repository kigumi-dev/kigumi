package main

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/sha512"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"io"
	"math/big"
	"time"
)

// deterministicSigner hides the reader crypto/x509 passes, so ecdsa signs
// with its nil-rand deterministic nonce and the certificates are stable.
type deterministicSigner struct{ *ecdsa.PrivateKey }

func (d deterministicSigner) Sign(_ io.Reader, digest []byte, opts crypto.SignerOpts) ([]byte, error) {
	return d.PrivateKey.Sign(nil, digest, opts)
}

var (
	chainStart = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	chainEnd   = time.Date(2049, 1, 1, 0, 0, 0, 0, time.UTC)
	chainNow   = time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
)

func amdName(cn string) pkix.Name {
	return pkix.Name{
		OrganizationalUnit: []string{"Engineering"}, Country: []string{"US"}, Locality: []string{"Santa Clara"},
		Province: []string{"CA"}, Organization: []string{"Advanced Micro Devices"}, CommonName: cn,
	}
}

func issue(template, parent *x509.Certificate, key *ecdsa.PublicKey, signer *ecdsa.PrivateKey) *x509.Certificate {
	template.NotBefore, template.NotAfter = chainStart, chainEnd
	der := must(x509.CreateCertificate(nil, template, parent, key, deterministicSigner{signer}))
	return must(x509.ParseCertificate(der))
}

func authority(serial int64, cn string, key *ecdsa.PrivateKey, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) *x509.Certificate {
	template := &x509.Certificate{
		SerialNumber: big.NewInt(serial), Subject: amdName(cn), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign, SignatureAlgorithm: x509.ECDSAWithSHA384,
	}
	if parent == nil {
		return issue(template, template, &key.PublicKey, key)
	}
	template.MaxPathLenZero = true
	return issue(template, parent, &key.PublicKey, parentKey)
}

// endorsement is what an AMD endorsement certificate states: the TCB
// components by SPL extension index and, for a VCEK, the hwID.
type endorsement struct {
	spl  map[int]int
	hwid []byte
}

func amdOid(parts ...int) asn1.ObjectIdentifier {
	return append(asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 3704, 1}, parts...)
}

func endorsed(serial int64, cn string, key *ecdsa.PrivateKey, e endorsement, ask *x509.Certificate, askKey *ecdsa.PrivateKey) *x509.Certificate {
	extensions := []pkix.Extension{{Id: amdOid(1), Value: must(asn1.Marshal(1))}}
	for _, index := range []int{1, 2, 3, 8, 9} {
		if value, ok := e.spl[index]; ok {
			extensions = append(extensions, pkix.Extension{Id: amdOid(3, index), Value: must(asn1.Marshal(value))})
		}
	}
	if e.hwid != nil {
		extensions = append(extensions, pkix.Extension{Id: amdOid(4), Value: e.hwid})
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(serial), Subject: amdName(cn), ExtraExtensions: extensions,
		SignatureAlgorithm: x509.ECDSAWithSHA384,
	}
	cert := issue(template, ask, &key.PublicKey, askKey)
	if err := cert.CheckSignatureFrom(ask); err != nil {
		panic(err)
	}
	return cert
}

// turinTcb is a Turin REPORTED_TCB (FMC, BOOT_LOADER, TEE, SNP, then
// MICROCODE in byte 7) and the SPL extensions certifying it.
func turinTcb(fmc, bl, tee, snp, ucode int) ([]byte, map[int]int) {
	return []byte{byte(fmc), byte(bl), byte(tee), byte(snp), 0, 0, 0, byte(ucode)},
		map[int]int{9: fmc, 1: bl, 2: tee, 3: snp, 8: ucode}
}

// milanTcb is a Milan or Genoa REPORTED_TCB (BOOT_LOADER, TEE, SNP in byte 6,
// MICROCODE in byte 7) and its SPL extensions.
func milanTcb(bl, tee, snp, ucode int) ([]byte, map[int]int) {
	return []byte{byte(bl), byte(tee), 0, 0, 0, 0, byte(snp), byte(ucode)},
		map[int]int{1: bl, 2: tee, 3: snp, 8: ucode}
}

func keyDigest(key *ecdsa.PrivateKey) string {
	sum := sha512.Sum384(must(key.PublicKey.Bytes()))
	return "ok key=" + hex.EncodeToString(sum[:])
}

func without(m map[int]int, index int) map[int]int {
	out := map[int]int{}
	for k, v := range m {
		if k != index {
			out[k] = v
		}
	}
	return out
}

func chainSuite() suite {
	vcek := key("kigumi conformance sev vcek")
	old := key("kigumi conformance sev vcek old tcb")
	vlek := key("kigumi conformance sev vlek")
	arkKey := key("kigumi conformance sev ark")
	askKey := key("kigumi conformance sev ask")
	ark := authority(1, "ARK-Kigumi", arkKey, nil, nil)
	ask := authority(2, "SEV-Kigumi", askKey, ark, arkKey)
	h := hex.EncodeToString
	pair := func(leaf *x509.Certificate) string { return h(append(append([]byte(nil), leaf.Raw...), ask.Raw...)) }
	block := idBlock(guestPolicy)
	idWire := idAuth(key("kigumi conformance sev id key"), nil, block)[idKeyOff : idKeyOff+idKeySize]
	signed := func(signer *ecdsa.PrivateKey, shape reportShape) []byte {
		shape.policy, shape.idKey = guestPolicy, idWire
		return report(signer, shape)
	}

	// Turin: an 8-byte hwID, which is CHIP_ID[0..8] with the rest of CHIP_ID zero.
	hwid8 := counting(0xd0, 8)
	turinChip := append(append([]byte(nil), hwid8...), make([]byte, 56)...)
	otherHwid8 := append([]byte(nil), hwid8...)
	otherHwid8[0] ^= 1
	tailChip := append([]byte(nil), turinChip...)
	tailChip[63] = 1
	turinNow, turinSpl := turinTcb(1, 2, 3, 4, 8)
	turinOld, turinOldSpl := turinTcb(1, 2, 3, 2, 5)
	turinReport := signed(vcek, reportShape{chipID: turinChip, reportedTcb: turinNow})
	byOld := signed(old, reportShape{chipID: turinChip, reportedTcb: turinNow})
	byOldHonest := signed(old, reportShape{chipID: turinChip, reportedTcb: turinOld})
	byVlek := signed(vlek, reportShape{chipID: turinChip, reportedTcb: turinNow, signingKey: 1})
	turinGood := pair(endorsed(10, "SEV-VCEK", vcek, endorsement{turinSpl, hwid8}, ask, askKey))
	turinOldChain := pair(endorsed(11, "SEV-VCEK", old, endorsement{turinOldSpl, hwid8}, ask, askKey))

	// Milan: a 64-byte hwID equal to CHIP_ID, and no FMC component.
	milan := []byte{0x19, 0x01, 0x01}
	milanChip := counting(0xd0, 64)
	milanNow, milanSpl := milanTcb(2, 3, 4, 8)
	milanReport := signed(vcek, reportShape{cpuid: milan, chipID: milanChip, reportedTcb: milanNow})
	claimsMore, _ := milanTcb(9, 9, 9, 9)
	milanClaims := signed(vcek, reportShape{cpuid: milan, chipID: milanChip, reportedTcb: claimsMore})
	milanGood := pair(endorsed(20, "SEV-VCEK", vcek, endorsement{milanSpl, milanChip}, ask, askKey))

	now := chainNow.UnixMilli()
	chainOf := func(id, expected, chain string, report []byte) vector {
		return vector{ID: id, Op: "verify-chain", Expected: expected, Hex: chain, Hex2: h(ark.Raw), Hex3: h(report), Now: now}
	}
	endorsedOf := func(id, expected, chain string, report []byte, minTcb uint64) vector {
		return vector{ID: id, Op: "verify-live", Expected: expected, Hex: h(report), Hex2: chain, Hex3: h(ark.Raw),
			Nonce: h(report[0x50:0x90]), Measurement: h(report[0x90:0xc0]), Now: now, MinTcb: minTcb}
	}
	reuse := func(id, expected, chain string, bound, verified []byte, minTcb uint64) vector {
		return vector{ID: id, Op: "verify-reuse", Expected: expected, Hex: h(verified), Hex2: chain, Hex3: h(ark.Raw),
			Report2: h(bound), Now: now, MinTcb: minTcb}
	}
	turinFloor := uint64(0x0800000004030201)
	milanFloor := uint64(0x0804000000000305)
	certified := "ok status=certified-report-key v5 vmpl=1"
	return suite{
		Primitive: "snp-chain",
		Source:    "A deterministic AMD-shaped ARK -> ASK -> VCEK/VLEK chain (ECDSA P-384, generate.go and chain.go) whose leaves carry the VCEK TCB and hwID extensions in the Turin shape (8-byte hwID, fmcSPL) and the Milan shape (64-byte hwID); no real Turin certificate or report was available. std/tee/sev must bind the leaf to the REPORTED_TCB and CHIP_ID of every report it verifies",
		Vectors: []vector{
			chainOf("turin-vcek-bound", keyDigest(vcek), turinGood, turinReport),
			chainOf("turin-vcek-old-tcb", "error:vcek-mismatch", turinOldChain, byOld),
			chainOf("turin-vcek-other-chip", "error:vcek-mismatch", pair(endorsed(12, "SEV-VCEK", vcek, endorsement{turinSpl, otherHwid8}, ask, askKey)), turinReport),
			chainOf("turin-chip-id-tail", "error:vcek-mismatch", turinGood, signed(vcek, reportShape{chipID: tailChip, reportedTcb: turinNow})),
			chainOf("turin-vcek-no-hwid", "error:vcek-mismatch", pair(endorsed(13, "SEV-VCEK", vcek, endorsement{turinSpl, nil}, ask, askKey)), turinReport),
			chainOf("turin-vcek-no-fmc", "error:vcek-mismatch", pair(endorsed(14, "SEV-VCEK", vcek, endorsement{without(turinSpl, 9), hwid8}, ask, askKey)), turinReport),
			chainOf("turin-report-64-byte-hwid", "error:vcek-mismatch", pair(endorsed(15, "SEV-VCEK", vcek, endorsement{turinSpl, turinChip}, ask, askKey)), turinReport),
			chainOf("vlek-bound", keyDigest(vlek), pair(endorsed(16, "SEV-VLEK", vlek, endorsement{turinSpl, nil}, ask, askKey)), byVlek),
			chainOf("vlek-with-hwid", "error:vcek-mismatch", pair(endorsed(17, "SEV-VLEK", vlek, endorsement{turinSpl, hwid8}, ask, askKey)), byVlek),
			chainOf("milan-vcek-bound", keyDigest(vcek), milanGood, milanReport),
			chainOf("milan-vcek-no-ucode", "error:vcek-mismatch", pair(endorsed(21, "SEV-VCEK", vcek, endorsement{without(milanSpl, 8), milanChip}, ask, askKey)), milanReport),
			chainOf("milan-report-8-byte-hwid", "error:vcek-mismatch", pair(endorsed(22, "SEV-VCEK", vcek, endorsement{turinSpl, milanChip[:8]}, ask, askKey)), milanReport),
			endorsedOf("endorsed-valid", certified, turinGood, turinReport, turinFloor),
			endorsedOf("endorsed-old-key-claims-current-tcb", "error:vcek-mismatch", turinOldChain, byOld, turinFloor),
			endorsedOf("endorsed-old-key-old-tcb-floor", "error:policy-rejected", turinOldChain, byOldHonest, turinFloor),
			endorsedOf("endorsed-old-key-old-tcb-no-floor", certified, turinOldChain, byOldHonest, 0),
			reuse("reuse-bound-key-other-report", "error:vcek-mismatch", milanGood, milanReport, milanClaims, milanFloor),
			reuse("reuse-bound-key-same-report", certified, milanGood, milanReport, milanReport, 0),
		},
	}
}
