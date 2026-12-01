// Command generate writes cca_es384.json: CCA tokens and CMW collections
// signed with fixed P-384 keys (COSE ES384), shaped like cca_token.json.
package main

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/asn1"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
)

const (
	es384 = -35
	es512 = -36
)

type vector struct {
	ID        string   `json:"id"`
	Op        string   `json:"op"`
	Expected  string   `json:"expected"`
	Hex       string   `json:"hex"`
	Nonce     string   `json:"nonce,omitempty"`
	Rim       string   `json:"rim,omitempty"`
	Rems      []string `json:"rems,omitempty"`
	ReportKey string   `json:"reportKey,omitempty"`
}

type suite struct {
	Primitive string   `json:"primitive"`
	Source    string   `json:"source"`
	Vectors   []vector `json:"vectors"`
}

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

func p521Key(label string) *ecdsa.PrivateKey {
	seed := sha512.Sum512([]byte(label))
	return must(ecdsa.ParseRawPrivateKey(elliptic.P521(), append([]byte{0, 0}, seed[:]...)))
}

func counting(start byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = start + byte(i)
	}
	return out
}

func flip(raw []byte, at int) []byte {
	out := append([]byte(nil), raw...)
	out[at] ^= 1
	return out
}

// coseKey is the EC2 COSE_Key {1: 2, 3: alg, -1: crv, -2: x, -3: y}.
func coseKey(alg, crv int64, x, y []byte) []byte {
	return mapOf(pair(uint64v(1), uint64v(2)), pair(intv(3), intv(alg)), pair(intv(-1), intv(crv)), pair(intv(-2), bstr(x)), pair(intv(-3), bstr(y)))
}

func p384Key(priv *ecdsa.PrivateKey) []byte {
	point := must(priv.PublicKey.Bytes())
	return coseKey(es384, 2, point[1:49], point[49:])
}

// sign1 is the tagged COSE_Sign1 over payload, signed deterministically (nil
// rand) over the Sig_structure ["Signature1", protected, empty aad, payload].
func sign1(alg int64, priv *ecdsa.PrivateKey, payload []byte) []byte {
	protected := mapOf(pair(uint64v(1), intv(alg)))
	sigStructure := array(tstr("Signature1"), bstr(protected), bstr(nil), bstr(payload))
	hash, size := crypto.SHA384, 48
	if alg == es512 {
		hash, size = crypto.SHA512, 66
	}
	h := hash.New()
	h.Write(sigStructure)
	digest := h.Sum(nil)
	der := must(priv.Sign(nil, digest, hash))
	var rs struct{ R, S *big.Int }
	if _, err := asn1.Unmarshal(der, &rs); err != nil {
		panic(err)
	}
	if !ecdsa.Verify(&priv.PublicKey, digest, rs.R, rs.S) {
		panic("COSE signature does not verify")
	}
	signature := append(rs.R.FillBytes(make([]byte, size)), rs.S.FillBytes(make([]byte, size))...)
	return tag(18, array(bstr(protected), mapOf(), bstr(payload), bstr(signature)))
}

var (
	challenge = counting(0x00, 64)
	rim       = counting(0x80, 32)
	rems      = [][]byte{counting(0xa0, 32), counting(0xc0, 32), counting(0xe0, 32), counting(0x00, 32)}
)

func realmClaims(rak []byte) []byte {
	measurements := array(bstr(rems[0]), bstr(rems[1]), bstr(rems[2]), bstr(rems[3]))
	return mapOf(
		pair(uint64v(10), bstr(challenge)),
		pair(uint64v(256), bstr(append([]byte{0x01}, counting(0x10, 32)...))),
		pair(uint64v(265), tstr("tag:arm.com,2026:realm#2.0.0")),
		pair(uint64v(44235), bstr(counting(0x40, 64))),
		pair(uint64v(44236), tstr("sha-256")),
		pair(uint64v(44237), bstr(rak)),
		pair(uint64v(44238), bstr(rim)),
		pair(uint64v(44239), measurements),
		pair(uint64v(44240), tstr("sha-256")),
		pair(uint64v(44243), uint64v(1)),
	)
}

func platformClaims(rak []byte) []byte {
	binding := sha256.Sum256(rak)
	return mapOf(
		pair(uint64v(265), tstr("tag:arm.com,2026:cca_platform#2.0.0;delegated")),
		pair(uint64v(2408), bstr(binding[:])),
	)
}

func collection(platform, realm []byte) []byte {
	return tag(907, mapOf(
		pair(uint64v(44234), array(uint64v(263), bstr(platform))),
		pair(uint64v(44241), array(uint64v(263), bstr(realm))),
	))
}

func es384Suite() suite {
	rak := key("kigumi conformance cca rak p384")
	cpak := key("kigumi conformance cca platform p384")
	other := key("kigumi conformance cca other platform p384")
	rakKey := p384Key(rak)
	realm := sign1(es384, rak, realmClaims(rakKey))
	platform := sign1(es384, cpak, platformClaims(rakKey))
	h := hex.EncodeToString
	digest := sha256.Sum256(rakKey)
	token := fmt.Sprintf("ok alg=sha-256 rim=%s rem0=%s mec=1 lfa=9 digest=%s", h(rim), h(rems[0]), h(digest[:]))
	attested := fmt.Sprintf("ok rim=%s rem0=%s mec=1", h(rim), h(rems[0]))
	p256Key := coseKey(es384, 1, counting(0x20, 32), counting(0x40, 32))
	wrongCurve := sign1(es384, rak, realmClaims(p256Key))
	p521 := p521Key("kigumi conformance cca rak p521")
	p521Point := must(p521.PublicKey.Bytes())
	es512Token := sign1(es512, p521, realmClaims(coseKey(es512, 3, p521Point[1:67], p521Point[67:])))
	attest := func(id, expected string, evidence []byte, platformKey []byte) vector {
		hexRems := []string{h(rems[0]), h(rems[1]), h(rems[2]), h(rems[3])}
		return vector{ID: id, Op: "attest-cca", Expected: expected, Hex: h(evidence), Nonce: h(challenge), Rim: h(rim), Rems: hexRems, ReportKey: h(platformKey)}
	}
	return suite{
		Primitive: "cca-es384",
		Source:    "Deterministic Arm CCA realm and platform tokens and a CMW collection (generate.go) signed with fixed P-384 keys as COSE ES384 and checked with crypto/ecdsa; std/tee/cca verifies ES384 with std/crypto/p384",
		Vectors: []vector{
			{ID: "es384-realm-valid", Op: "cca-token", Expected: token, Hex: h(realm)},
			{ID: "es384-realm-forged", Op: "cca-token", Expected: "error:forged", Hex: h(flip(realm, len(realm)-1))},
			{ID: "es384-realm-p256-key", Op: "cca-token", Expected: "error:unsupported", Hex: h(wrongCurve)},
			{ID: "es512-realm", Op: "cca-token", Expected: "error:unsupported-algorithm", Hex: h(es512Token)},
			attest("es384-attest-valid", attested, collection(platform, realm), p384Key(cpak)),
			attest("es384-attest-forged-platform", "error:cca-forged", collection(flip(platform, len(platform)-1), realm), p384Key(cpak)),
			attest("es384-attest-other-platform-key", "error:cca-forged", collection(platform, realm), p384Key(other)),
		},
	}
}

func main() {
	check := flag.Bool("check", false, "check that the generated fixtures are current")
	dir := flag.String("dir", "testdata/conformance/cca", "fixture directory")
	flag.Parse()
	path := filepath.Join(*dir, "cca_es384.json")
	data := append(must(json.MarshalIndent(es384Suite(), "", "  ")), '\n')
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
