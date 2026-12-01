package main

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"io"
	"math/big"
	"time"
)

var (
	oidSgxExtension = asn1.ObjectIdentifier{1, 2, 840, 113741, 1, 13, 1}
	oidEcdsaSha256  = asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 2}
	oidCrlNumber    = asn1.ObjectIdentifier{2, 5, 29, 20}
	oidAuthorityKey = asn1.ObjectIdentifier{2, 5, 29, 35}
	oidReasonCode   = asn1.ObjectIdentifier{2, 5, 29, 21}
)

type signer struct{ key *ecdsa.PrivateKey }

func (s signer) Public() crypto.PublicKey { return s.key.Public() }

func (s signer) Sign(_ io.Reader, digest []byte, opts crypto.SignerOpts) ([]byte, error) {
	return s.key.Sign(nil, digest, opts)
}

func fixedKey(label string, curve elliptic.Curve) *ecdsa.PrivateKey {
	digest := sha256.Sum256([]byte("kigumi TDX fixture " + label))
	d := new(big.Int).SetBytes(digest[:])
	d.Mod(d, new(big.Int).Sub(curve.Params().N, big.NewInt(1)))
	d.Add(d, big.NewInt(1))
	x, y := curve.ScalarBaseMult(d.Bytes())
	return &ecdsa.PrivateKey{PublicKey: ecdsa.PublicKey{Curve: curve, X: x, Y: y}, D: d}
}

// sign returns the raw r || s form DCAP structures carry.
func sign(key *ecdsa.PrivateKey, message []byte) []byte {
	digest := sha256.Sum256(message)
	der := must(key.Sign(nil, digest[:], crypto.SHA256))
	var sig struct{ R, S *big.Int }
	if _, err := asn1.Unmarshal(der, &sig); err != nil {
		panic(err)
	}
	out := make([]byte, 64)
	sig.R.FillBytes(out[:32])
	sig.S.FillBytes(out[32:])
	return out
}

func pemCert(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func der(value any) []byte { return must(asn1.Marshal(value)) }

func derSequence(parts ...[]byte) []byte {
	var body []byte
	for _, part := range parts {
		body = append(body, part...)
	}
	return der(asn1.RawValue{Class: asn1.ClassUniversal, Tag: asn1.TagSequence, IsCompound: true, Bytes: body})
}

func sgxOid(arcs ...int) asn1.ObjectIdentifier {
	return append(append(asn1.ObjectIdentifier{}, oidSgxExtension...), arcs...)
}

// sgxExtension certifies the platform's SGX TCB, FMSPC and PCE ID in a PCK certificate.
func sgxExtension(components [16]byte, pceSvn int, fmspc, pceID []byte) []byte {
	var tcbParts [][]byte
	for i, svn := range components {
		tcbParts = append(tcbParts, derSequence(der(sgxOid(2, i+1)), der(int(svn))))
	}
	tcbParts = append(tcbParts, derSequence(der(sgxOid(2, 17)), der(pceSvn)), derSequence(der(sgxOid(2, 18)), der(components[:])))
	return derSequence(
		derSequence(der(sgxOid(1)), der([]byte("kigumi tdx ppid."))),
		derSequence(der(sgxOid(2)), derSequence(tcbParts...)),
		derSequence(der(sgxOid(3)), der(pceID)),
		derSequence(der(sgxOid(4)), der(fmspc)),
		derSequence(der(sgxOid(5)), der(asn1.Enumerated(0))),
	)
}

type authority struct {
	key  *ecdsa.PrivateKey
	cert *x509.Certificate
	der  []byte
}

type certSpec struct {
	serial              int64
	name, key           string
	ca                  bool
	pathLen             int
	notBefore, notAfter time.Time
	extra               []pkix.Extension
	curve               elliptic.Curve
}

func issue(spec certSpec, issuer *authority) *authority {
	curve := spec.curve
	if curve == nil {
		curve = elliptic.P256()
	}
	key := fixedKey(spec.key, curve)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(spec.serial), Subject: pkix.Name{CommonName: spec.name, Organization: []string{"Kigumi TDX Fixtures"}},
		NotBefore: spec.notBefore, NotAfter: spec.notAfter,
		IsCA: spec.ca, BasicConstraintsValid: true, MaxPathLen: spec.pathLen, MaxPathLenZero: spec.ca && spec.pathLen == 0,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment, ExtraExtensions: spec.extra,
	}
	if spec.ca {
		template.KeyUsage = x509.KeyUsageCertSign | x509.KeyUsageCRLSign
		digest := sha256.Sum256(elliptic.Marshal(curve, key.X, key.Y))
		template.SubjectKeyId = digest[:20]
	}
	parent, parentKey := template, key
	if issuer != nil {
		parent, parentKey = issuer.cert, issuer.key
	}
	raw := must(x509.CreateCertificate(nil, template, parent, &key.PublicKey, signer{parentKey}))
	return &authority{key: key, cert: must(x509.ParseCertificate(raw)), der: raw}
}

// crl is built by hand, as in the SGX generator, so the list carries the CRL
// Number and Authority Key Identifier QVL requires.
func crl(issuer *authority, thisUpdate, nextUpdate time.Time, revoked ...*authority) []byte {
	type entry struct {
		Serial     *big.Int
		Revoked    time.Time `asn1:"utc"`
		Extensions []pkix.Extension
	}
	type tbsList struct {
		Version    int
		Algorithm  pkix.AlgorithmIdentifier
		Issuer     asn1.RawValue
		ThisUpdate time.Time        `asn1:"utc"`
		NextUpdate time.Time        `asn1:"utc"`
		Revoked    []entry          `asn1:"optional"`
		Extensions []pkix.Extension `asn1:"tag:0,optional,explicit"`
	}
	keyID := struct {
		ID []byte `asn1:"optional,tag:0"`
	}{issuer.cert.SubjectKeyId}
	extensions := []pkix.Extension{{Id: oidCrlNumber, Value: der(big.NewInt(1))}, {Id: oidAuthorityKey, Value: der(keyID)}}
	var entries []entry
	for _, cert := range revoked {
		entries = append(entries, entry{Serial: cert.cert.SerialNumber, Revoked: thisUpdate, Extensions: []pkix.Extension{{Id: oidReasonCode, Value: der(asn1.Enumerated(1))}}})
	}
	tbs := der(tbsList{
		Version: 1, Algorithm: pkix.AlgorithmIdentifier{Algorithm: oidEcdsaSha256},
		Issuer: asn1.RawValue{FullBytes: issuer.cert.RawSubject}, ThisUpdate: thisUpdate, NextUpdate: nextUpdate,
		Revoked: entries, Extensions: extensions,
	})
	digest := sha256.Sum256(tbs)
	signature := must(issuer.key.Sign(nil, digest[:], crypto.SHA256))
	return derSequence(tbs, der(pkix.AlgorithmIdentifier{Algorithm: oidEcdsaSha256}), der(asn1.BitString{Bytes: signature, BitLength: len(signature) * 8}))
}
