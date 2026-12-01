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

type vector struct {
	ID          string   `json:"id"`
	Op          string   `json:"op"`
	Expected    string   `json:"expected"`
	Hex         string   `json:"hex"`
	Hex2        string   `json:"hex2,omitempty"`
	Hex3        string   `json:"hex3,omitempty"`
	ReportKey   string   `json:"reportKey,omitempty"`
	Nonce       string   `json:"nonce,omitempty"`
	Measurement string   `json:"measurement,omitempty"`
	Now         int64    `json:"now,omitempty"`
	MinTcb      uint64   `json:"minTcb,omitempty"`
	Report2     string   `json:"report2,omitempty"`
	Options     []string `json:"options,omitempty"`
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
	authorDigestOff = 0x110
	authorKeyOff    = 0x880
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

// sign returns the wire r || s, 72 bytes each and little-endian, after
// checking the signature with crypto/ecdsa.
func sign(priv *ecdsa.PrivateKey, message []byte) []byte {
	digest := sha512.Sum384(message)
	der := must(priv.Sign(nil, digest[:], crypto.SHA384))
	if !ecdsa.VerifyASN1(&priv.PublicKey, digest[:], der) {
		panic("signature does not verify")
	}
	var rs struct{ R, S *big.Int }
	if _, err := asn1.Unmarshal(der, &rs); err != nil {
		panic(err)
	}
	return append(littleEndian(rs.R), littleEndian(rs.S)...)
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

// idAuth signs the ID block with `id` and, when `author` is set, the encoded
// ID key with the author key.
func idAuth(id, author *ecdsa.PrivateKey, block []byte) []byte {
	out := make([]byte, idAuthSize)
	binary.LittleEndian.PutUint32(out[0x000:], 1)
	binary.LittleEndian.PutUint32(out[0x004:], 1)
	wire := sign(id, block)
	copy(out[0x040:], wire[:scalarWireBytes])
	copy(out[0x088:], wire[scalarWireBytes:])
	copy(out[idKeyOff:], wireKey(&id.PublicKey))
	if author != nil {
		authorWire := sign(author, out[idKeyOff:idKeyOff+idKeySize])
		copy(out[0x680:], authorWire[:scalarWireBytes])
		copy(out[0x6c8:], authorWire[scalarWireBytes:])
		copy(out[authorKeyOff:], wireKey(&author.PublicKey))
	}
	return out
}

type reportShape struct {
	policy       uint64
	idKey        []byte
	authorKey    []byte
	idKeyDigest  []byte
	authorDigest []byte
	signingKey   byte
	reportedTcb  []byte
	chipID       []byte
	cpuid        []byte
}

func report(vcek *ecdsa.PrivateKey, shape reportShape) []byte {
	out := make([]byte, reportSize)
	binary.LittleEndian.PutUint32(out[0x00:], 5)
	binary.LittleEndian.PutUint32(out[0x04:], 7)
	binary.LittleEndian.PutUint64(out[0x08:], shape.policy)
	copy(out[0x10:], familyID)
	copy(out[0x20:], imageID)
	binary.LittleEndian.PutUint32(out[0x30:], 1)
	binary.LittleEndian.PutUint32(out[0x34:], 1)
	copy(out[0x38:], counting(1, 8))
	out[0x40] = 0x25
	if shape.authorKey != nil {
		out[0x48] = 1
	}
	out[0x48] |= shape.signingKey << 2
	copy(out[0x50:], counting(0x00, 64))
	copy(out[0x90:], counting(0x40, 48))
	copy(out[0xc0:], counting(0x70, 32))
	idDigest := sha512.Sum384(shape.idKey)
	copy(out[idKeyDigestOff:], idDigest[:])
	if shape.idKeyDigest != nil {
		copy(out[idKeyDigestOff:], shape.idKeyDigest)
	}
	if shape.authorKey != nil {
		authorDigest := sha512.Sum384(shape.authorKey)
		copy(out[authorDigestOff:], authorDigest[:])
	}
	if shape.authorDigest != nil {
		copy(out[authorDigestOff:], shape.authorDigest)
	}
	copy(out[0x140:], counting(0xc0, 32))
	copy(out[0x180:], counting(1, 8))
	if shape.reportedTcb != nil {
		copy(out[0x180:], shape.reportedTcb)
	}
	copy(out[0x188:], []byte{0x1a, 0x11, 0x02})
	if shape.cpuid != nil {
		copy(out[0x188:], shape.cpuid)
	}
	copy(out[0x1a0:], counting(0xd0, 64))
	if shape.chipID != nil {
		copy(out[0x1a0:], shape.chipID)
	}
	copy(out[0x1e0:], counting(1, 8))
	copy(out[0x1e8:], []byte{9, 8, 7})
	copy(out[0x1ec:], []byte{6, 5, 4})
	copy(out[0x1f0:], counting(1, 8))
	out[0x200] = 3
	wire := sign(vcek, out[:reportSigned])
	copy(out[0x2a0:], wire[:scalarWireBytes])
	copy(out[0x2e8:], wire[scalarWireBytes:])
	return out
}

func flip(raw []byte, at int) []byte {
	out := append([]byte(nil), raw...)
	out[at] ^= 1
	return out
}

func reportSuite() suite {
	vcek := key("kigumi conformance sev vcek")
	id := key("kigumi conformance sev id key")
	author := key("kigumi conformance sev author key")
	block := idBlock(guestPolicy)
	auth := idAuth(id, nil, block)
	idWire := auth[idKeyOff : idKeyOff+idKeySize]
	raw := report(vcek, reportShape{policy: guestPolicy, idKey: idWire})
	h := hex.EncodeToString
	vcekPoint := h(must(vcek.PublicKey.Bytes()))
	idPoint := h(must(id.PublicKey.Bytes()))
	launch := func(id, expected string, report, block, auth []byte) vector {
		return vector{ID: id, Op: "verify", Expected: expected, Hex: h(report), Hex2: h(block), Hex3: h(auth), ReportKey: vcekPoint}
	}
	bare := func(id, expected string, report []byte, options ...string) vector {
		return vector{ID: id, Op: "verify", Expected: expected, Hex: h(report), ReportKey: vcekPoint, Options: append([]string{"no-id-block"}, options...)}
	}
	ok := "ok status=pinned-report-key v5 vmpl=1"
	wrongKey := launch("verify-wrong-report-key", "error:snp-forged", raw, block, auth)
	wrongKey.ReportKey = idPoint

	authored := idAuth(id, author, block)
	authorWire := authored[authorKeyOff : authorKeyOff+idKeySize]
	withAuthor := report(vcek, reportShape{policy: guestPolicy, idKey: idWire, authorKey: authorWire})
	wrongDigest := report(vcek, reportShape{policy: guestPolicy, idKey: idWire, authorKey: authorWire, authorDigest: make([]byte, 48)})
	debug := report(vcek, reportShape{policy: guestPolicy | 1<<19, idKey: idWire})
	smt := report(vcek, reportShape{policy: guestPolicy | 1<<16, idKey: idWire})
	return suite{
		Primitive: "snp-report",
		Source:    "Deterministic SNP reports and launch ID evidence (generate.go) signed with fixed P-384 keys and checked with crypto/ecdsa; std/tee/sev verifies every signature with std/crypto/p384",
		Vectors: []vector{
			launch("verify-valid", ok, raw, block, auth),
			launch("verify-block-policy", "error:inconsistent", raw, idBlock(otherPolicy), auth),
			wrongKey,
			launch("verify-forged-report", "error:snp-forged", flip(raw, 0xc0), block, auth),
			launch("verify-forged-id-block", "error:snp-forged", raw, block, flip(auth, 0x041)),
			launch("verify-author", ok, withAuthor, block, authored),
			launch("verify-author-forged", "error:snp-forged", withAuthor, block, flip(authored, 0x681)),
			launch("verify-author-digest", "error:inconsistent", wrongDigest, block, authored),
			launch("verify-author-missing", "error:inconsistent", withAuthor, block, auth),
			bare("verify-no-id-block", ok, raw),
			bare("verify-debug", "error:policy-rejected", debug),
			bare("verify-debug-allowed", "ok status=pinned-report-key v5 vmpl=1", debug, "allow-debug"),
			bare("verify-smt", "error:policy-rejected", smt),
			bare("verify-smt-allowed", ok, smt, "allow-smt"),
		},
	}
}

func write(path string, value any, check bool) {
	data := append(must(json.MarshalIndent(value, "", "  ")), '\n')
	if check {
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

func main() {
	check := flag.Bool("check", false, "check that the generated fixtures are current")
	dir := flag.String("dir", "testdata/conformance/sev", "fixture directory")
	flag.Parse()
	write(filepath.Join(*dir, "snp_report.json"), reportSuite(), *check)
	write(filepath.Join(*dir, "snp_live.json"), liveSuite(filepath.Join(*dir, "live")), *check)
	write(filepath.Join(*dir, "snp_chain.json"), chainSuite(), *check)
}
