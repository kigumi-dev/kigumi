package main

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha512"
	"encoding/asn1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
)

type signature struct {
	Key       string `json:"key"`
	Digest    string `json:"digest"`
	Signature string `json:"signature"`
}

type vector struct {
	ID         string      `json:"id"`
	Op         string      `json:"op"`
	Expected   string      `json:"expected"`
	Hex        string      `json:"hex"`
	Hex2       string      `json:"hex2"`
	Hex3       string      `json:"hex3"`
	ReportKey  string      `json:"reportKey"`
	Signatures []signature `json:"signatures,omitempty"`
}

type suite struct {
	Primitive string   `json:"primitive"`
	Source    string   `json:"source"`
	Vectors   []vector `json:"vectors"`
}

const (
	reportSize      = 0x4a0
	reportSigned    = 0x2a0
	idBlockSize     = 0x60
	idAuthSize      = 0x1000
	idKeyOff        = 0x240
	idKeySize       = 0x404
	idKeyDigestOff  = 0xe0
	guestPolicy     = 0x20100
	otherPolicy     = 0x20101
	scalarWireBytes = 72
)

var (
	familyID = []byte("KIGUMI-FAMILY-01")
	imageID  = []byte("KIGUMI-IMAGE-001")
)

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func key(label string) *ecdsa.PrivateKey {
	seed := sha512.Sum384([]byte(label))
	return must(ecdsa.ParseRawPrivateKey(elliptic.P384(), seed[:]))
}

func counting(start byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = start + byte(i)
	}
	return out
}

func littleEndian(value *big.Int) []byte {
	be := value.FillBytes(make([]byte, 48))
	out := make([]byte, scalarWireBytes)
	for i := range be {
		out[i] = be[len(be)-1-i]
	}
	return out
}

func wireKey(pub *ecdsa.PublicKey) []byte {
	point := must(pub.Bytes())
	out := make([]byte, idKeySize)
	binary.LittleEndian.PutUint32(out, 2)
	copy(out[4:], littleEndian(new(big.Int).SetBytes(point[1:49])))
	copy(out[76:], littleEndian(new(big.Int).SetBytes(point[49:])))
	return out
}

// sign returns the wire r || s (72 bytes each, little-endian) and the triple a
// verifier given the SEC1 key, SHA-384 digest and big-endian r || s accepts.
func sign(priv *ecdsa.PrivateKey, message []byte) ([]byte, signature) {
	digest := sha512.Sum384(message)
	der := must(priv.Sign(nil, digest[:], crypto.SHA384))
	if !ecdsa.VerifyASN1(&priv.PublicKey, digest[:], der) {
		panic("signature does not verify")
	}
	var rs struct{ R, S *big.Int }
	if _, err := asn1.Unmarshal(der, &rs); err != nil {
		panic(err)
	}
	wire := append(littleEndian(rs.R), littleEndian(rs.S)...)
	raw := append(rs.R.FillBytes(make([]byte, 48)), rs.S.FillBytes(make([]byte, 48))...)
	point := must(priv.PublicKey.Bytes())
	return wire, signature{Key: hex.EncodeToString(point), Digest: hex.EncodeToString(digest[:]), Signature: hex.EncodeToString(raw)}
}

func idBlock(policy uint64) []byte {
	out := make([]byte, idBlockSize)
	copy(out[0x00:], counting(0x40, 48))
	copy(out[0x30:], familyID)
	copy(out[0x40:], imageID)
	binary.LittleEndian.PutUint32(out[0x50:], 1)
	binary.LittleEndian.PutUint32(out[0x54:], 7)
	binary.LittleEndian.PutUint64(out[0x58:], policy)
	return out
}

func idAuth(id *ecdsa.PrivateKey, block []byte) ([]byte, signature) {
	out := make([]byte, idAuthSize)
	binary.LittleEndian.PutUint32(out[0x000:], 1)
	binary.LittleEndian.PutUint32(out[0x004:], 1)
	wire, triple := sign(id, block)
	copy(out[0x040:], wire[:scalarWireBytes])
	copy(out[0x088:], wire[scalarWireBytes:])
	copy(out[idKeyOff:], wireKey(&id.PublicKey))
	return out, triple
}

func report(vcek *ecdsa.PrivateKey, idKey []byte) ([]byte, signature) {
	out := make([]byte, reportSize)
	binary.LittleEndian.PutUint32(out[0x00:], 5)
	binary.LittleEndian.PutUint32(out[0x04:], 7)
	binary.LittleEndian.PutUint64(out[0x08:], guestPolicy)
	copy(out[0x10:], familyID)
	copy(out[0x20:], imageID)
	binary.LittleEndian.PutUint32(out[0x30:], 1)
	binary.LittleEndian.PutUint32(out[0x34:], 1)
	copy(out[0x38:], counting(1, 8))
	out[0x40] = 0x25
	copy(out[0x50:], counting(0x00, 64))
	copy(out[0x90:], counting(0x40, 48))
	copy(out[0xc0:], counting(0x70, 32))
	digest := sha512.Sum384(idKey)
	copy(out[idKeyDigestOff:], digest[:])
	copy(out[0x140:], counting(0xc0, 32))
	copy(out[0x180:], counting(1, 8))
	copy(out[0x188:], []byte{0x1a, 0x11, 0x02})
	copy(out[0x1a0:], counting(0xd0, 64))
	copy(out[0x1e0:], counting(1, 8))
	copy(out[0x1e8:], []byte{9, 8, 7})
	copy(out[0x1ec:], []byte{6, 5, 4})
	copy(out[0x1f0:], counting(1, 8))
	out[0x200] = 3
	wire, triple := sign(vcek, out[:reportSigned])
	copy(out[0x2a0:], wire[:scalarWireBytes])
	copy(out[0x2e8:], wire[scalarWireBytes:])
	return out, triple
}

func reportSuite() suite {
	vcek := key("kigumi conformance sev vcek")
	id := key("kigumi conformance sev id key")
	block := idBlock(guestPolicy)
	auth, blockTriple := idAuth(id, block)
	raw, reportTriple := report(vcek, auth[idKeyOff:idKeyOff+idKeySize])
	h := hex.EncodeToString
	vcekPoint := must(vcek.PublicKey.Bytes())
	idPoint := must(id.PublicKey.Bytes())
	signed := []signature{reportTriple, blockTriple}
	base := func(id, expected string) vector {
		return vector{ID: id, Op: "verify", Expected: expected, Hex: h(raw), Hex2: h(block), Hex3: h(auth), ReportKey: h(vcekPoint), Signatures: signed}
	}
	wrongKey := base("verify-wrong-report-key", "error:snp-forged")
	wrongKey.ReportKey = h(idPoint)
	otherBlock := base("verify-block-policy", "error:inconsistent")
	otherBlock.Hex2 = h(idBlock(otherPolicy))
	forged := base("verify-forged-report", "error:snp-forged")
	tampered := append([]byte(nil), raw...)
	tampered[0xc0] ^= 1
	forged.Hex = h(tampered)
	return suite{
		Primitive: "snp-report",
		Source:    "Deterministic SNP report and launch ID evidence (generate.go) signed with fixed P-384 keys; std has no P-384, so the conformance program accepts exactly the (key, SHA-384 digest, r || s) triples the generator signed and verified",
		Vectors:   []vector{base("verify-valid", "ok status=pinned-report-key v5 vmpl=1"), otherBlock, wrongKey, forged},
	}
}

func main() {
	check := flag.Bool("check", false, "check that the generated fixtures are current")
	dir := flag.String("dir", "testdata/conformance/sev", "fixture directory")
	flag.Parse()
	path := filepath.Join(*dir, "snp_report.json")
	data := append(must(json.MarshalIndent(reportSuite(), "", "  ")), '\n')
	if *check {
		current, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(data, current) {
			panic(fmt.Sprintf("stale fixture %s", path))
		}
		return
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		panic(err)
	}
}
