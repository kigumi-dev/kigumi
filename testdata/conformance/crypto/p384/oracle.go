package main

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha512"
	"encoding/asn1"
	"fmt"
	"math/big"
)

const size = 48

var (
	curveP = elliptic.P384().Params().P
	curveN = elliptic.P384().Params().N
)

// keyError is the error std/crypto/p384 reports for an unusable public key,
// in the order it checks, or "" for a valid point.
func keyError(public []byte) string {
	if len(public) == 1 && public[0] == 0 {
		return "error:p384: point at infinity"
	}
	if len(public) != 2*size+1 {
		return fmt.Sprintf("error:p384: public key must be %d bytes", 2*size+1)
	}
	if public[0] != 4 {
		return "error:p384: invalid public key encoding"
	}
	x := new(big.Int).SetBytes(public[1 : 1+size])
	y := new(big.Int).SetBytes(public[1+size:])
	if x.Cmp(curveP) >= 0 || y.Cmp(curveP) >= 0 {
		return "error:p384: invalid public key encoding"
	}
	if _, err := ecdh.P384().NewPublicKey(public); err != nil {
		return "error:p384: point is not on the curve"
	}
	return ""
}

func ecdsaKey(public []byte) *ecdsa.PublicKey {
	return must(ecdsa.ParseUncompressedPublicKey(elliptic.P384(), public))
}

// verdict is what `p384.verifyMessage` prints for a fixed-width r || s.
func verdict(public, message, signature []byte) string {
	if len(signature) != 2*size {
		return fmt.Sprintf("error:p384: signature must be %d bytes", 2*size)
	}
	if e := keyError(public); e != "" {
		return e
	}
	r := new(big.Int).SetBytes(signature[:size])
	s := new(big.Int).SetBytes(signature[size:])
	if r.Sign() == 0 || s.Sign() == 0 || r.Cmp(curveN) >= 0 || s.Cmp(curveN) >= 0 {
		return "false"
	}
	digest := sha512.Sum384(message)
	return fmt.Sprint(ecdsa.Verify(ecdsaKey(public), digest[:], r, s))
}

// fixedFromDer mirrors `p384.signatureFromDer`: strict DER (it must
// re-encode to the same bytes), non-negative integers, at most 48 bytes each.
func fixedFromDer(der []byte) ([]byte, bool) {
	var rs struct{ R, S *big.Int }
	rest, err := asn1.Unmarshal(der, &rs)
	if err != nil || len(rest) != 0 {
		return nil, false
	}
	again, err := asn1.Marshal(rs)
	if err != nil || string(again) != string(der) {
		return nil, false
	}
	if rs.R.Sign() < 0 || rs.S.Sign() < 0 || len(rs.R.Bytes()) > size || len(rs.S.Bytes()) > size {
		return nil, false
	}
	return append(rs.R.FillBytes(make([]byte, size)), rs.S.FillBytes(make([]byte, size))...), true
}

func derVerdict(public, message, der []byte) string {
	fixed, ok := fixedFromDer(der)
	if !ok {
		return "error:p384: invalid DER signature"
	}
	return verdict(public, message, fixed)
}

// agree panics when the computed output contradicts the upstream verdict.
func agree(id, result, got string) {
	switch result {
	case "valid":
		if got != "true" {
			panic(fmt.Sprintf("%s: upstream valid, computed %s", id, got))
		}
	case "invalid":
		if got == "true" {
			panic(fmt.Sprintf("%s: upstream invalid, computed true", id))
		}
	case "acceptable":
	default:
		panic(fmt.Sprintf("%s: unknown result %q", id, result))
	}
}
