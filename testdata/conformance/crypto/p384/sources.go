package main

import (
	"bufio"
	"bytes"
	"crypto/ecdh"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
)

func unhex(s string) []byte {
	return must(hex.DecodeString(s))
}

func pad(b []byte) []byte {
	return new(big.Int).SetBytes(b).FillBytes(make([]byte, size))
}

func rfc6979Vectors() []vector {
	x := "6b9d3dad2e1b8c1c05b19875b6659f4de23c3b667bf297ba9aa47740787137d896d5724e4c70a825f872c9ea60d2edf5"
	public := "04" + "ec3a4e415b4e19a4568618029f427fa5da9a8bc4ae92e02e06aae5286b300c64def8f0ea9055866064a254515480bc13" +
		"8015d9b72d7d57244ea8ef9ac0c621896708a59367f9dfb9f54ca84b3f1c9db1288b231c3ae0d4fe7344fd2533264720"
	sample := "94edbb92a5ecb8aad4736e56c691916b3f88140666ce9fa73d64c4ea95ad133c81a648152e44acf96e36dd1e80fabe46" +
		"99ef4aeb15f178cea1fe40db2603138f130e740a19624526203b6351d0a3a94fa329c145786e679e7b82c71a38628ac8"
	test := "8203b63d3c853e8d77227fb377bcf7b7b772e97892a80f36ab775d509d7a5feb0542a7f0812998da8f1dd3ca3cf023db" +
		"ddd0760448d42d8a43af45af836fce4de8be06b485e9b61b827c2f13173923e06a739f040649a667bf3b828246baa5a5"
	derived := must(must(ecdh.P384().NewPrivateKey(unhex(x))).PublicKey(), nil)
	if hex.EncodeToString(derived.Bytes()) != public {
		panic("RFC 6979 A.2.6 public key does not match its private key")
	}
	for _, sig := range []struct{ message, signature string }{{"sample", sample}, {"test", test}} {
		if verdict(unhex(public), []byte(sig.message), unhex(sig.signature)) != "true" {
			panic("RFC 6979 A.2.6 signature does not verify")
		}
	}
	h := hex.EncodeToString
	return []vector{
		{ID: "rfc6979-public", Op: "p384-public", Secret: x, Expected: public},
		{ID: "rfc6979-sign-sample", Op: "p384-ecdsa-sign", Secret: x, Message: h([]byte("sample")), Expected: sample},
		{ID: "rfc6979-sign-test", Op: "p384-ecdsa-sign", Secret: x, Message: h([]byte("test")), Expected: test},
		{ID: "rfc6979-verify-test", Op: "p384-ecdsa-verify", Public: public, Message: h([]byte("test")), Signature: test, Expected: "true"},
	}
}

// cavpVectors reads the [P-384,SHA-384] section of SigVer.rsp.
func cavpVectors(data []byte) []vector {
	var out []vector
	in := false
	fields := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "[") {
			in = line == "[P-384,SHA-384]"
			continue
		}
		name, value, ok := strings.Cut(line, " = ")
		if !in || !ok {
			continue
		}
		fields[name] = value
		if name != "Result" {
			continue
		}
		public := append(append([]byte{4}, pad(unhex(fields["Qx"]))...), pad(unhex(fields["Qy"]))...)
		signature := append(pad(unhex(fields["R"])), pad(unhex(fields["S"]))...)
		id := fmt.Sprintf("cavp-sigver-%d", len(out)+1)
		got := verdict(public, unhex(fields["Msg"]), signature)
		result := "invalid"
		if strings.HasPrefix(value, "P") {
			result = "valid"
		}
		agree(id, result, got)
		out = append(out, vector{ID: id, Op: "p384-ecdsa-verify", Public: hex.EncodeToString(public), Message: fields["Msg"], Signature: hex.EncodeToString(signature), Expected: got})
		fields = map[string]string{}
	}
	if len(out) != 15 {
		panic(fmt.Sprintf("CAVP [P-384,SHA-384] has %d vectors, want 15", len(out)))
	}
	return out
}

type wycheproof struct {
	TestGroups []struct {
		PublicKey struct {
			Uncompressed string `json:"uncompressed"`
		} `json:"publicKey"`
		Tests []struct {
			TcID    int      `json:"tcId"`
			Flags   []string `json:"flags"`
			Msg     string   `json:"msg"`
			Sig     string   `json:"sig"`
			Public  string   `json:"public"`
			Private string   `json:"private"`
			Shared  string   `json:"shared"`
			Result  string   `json:"result"`
		} `json:"tests"`
	} `json:"testGroups"`
}

func parseWycheproof(data []byte) wycheproof {
	var w wycheproof
	if err := json.Unmarshal(data, &w); err != nil {
		panic(err)
	}
	return w
}

func p1363Vectors(data []byte) []vector {
	var out []vector
	for _, g := range parseWycheproof(data).TestGroups {
		for _, t := range g.Tests {
			id := fmt.Sprintf("wp-p1363-tc%d", t.TcID)
			got := verdict(unhex(g.PublicKey.Uncompressed), unhex(t.Msg), unhex(t.Sig))
			agree(id, t.Result, got)
			out = append(out, vector{ID: id, Op: "p384-ecdsa-verify", Public: g.PublicKey.Uncompressed, Message: t.Msg, Signature: t.Sig, Expected: got})
		}
	}
	return out
}

// derFlags are the Wycheproof flags about the signature encoding; the
// arithmetic cases are already covered by the P1363 file.
var derFlags = map[string]bool{
	"BerEncodedSignature": true, "InvalidEncoding": true, "InvalidTypesInSignature": true,
	"MissingZero": true, "ModifiedInteger": true, "ModifiedSignature": true,
	"RangeCheck": true, "IntegerOverflow": true, "ValidSignature": true,
}

func derVectors(data []byte) []vector {
	var out []vector
	for _, g := range parseWycheproof(data).TestGroups {
		for _, t := range g.Tests {
			if len(t.Flags) != 1 || !derFlags[t.Flags[0]] {
				continue
			}
			id := fmt.Sprintf("wp-der-tc%d", t.TcID)
			got := derVerdict(unhex(g.PublicKey.Uncompressed), unhex(t.Msg), unhex(t.Sig))
			agree(id, t.Result, got)
			out = append(out, vector{ID: id, Op: "p384-ecdsa-verify-der", Public: g.PublicKey.Uncompressed, Message: t.Msg, DER: t.Sig, Expected: got})
		}
	}
	return out
}

// ecdhVectors keeps every test except all but the first four of each flag
// set, so the 665 doubling cases do not dominate the corpus.
func ecdhVectors(data []byte) []vector {
	var out []vector
	seen := map[string]int{}
	for _, g := range parseWycheproof(data).TestGroups {
		for _, t := range g.Tests {
			flags := strings.Join(t.Flags, ",")
			if seen[flags] >= 4 {
				continue
			}
			seen[flags]++
			id := fmt.Sprintf("wp-ecdh-tc%d", t.TcID)
			secret := pad(unhex(t.Private))
			public := unhex(t.Public)
			expected := keyError(public)
			if expected == "" {
				priv := must(ecdh.P384().NewPrivateKey(secret))
				shared := must(priv.ECDH(must(ecdh.P384().NewPublicKey(public))))
				expected = hex.EncodeToString(shared)
				if t.Result == "valid" && expected != t.Shared {
					panic(id + ": shared secret differs from Wycheproof")
				}
			} else if t.Result == "valid" {
				panic(id + ": upstream valid, computed " + expected)
			}
			out = append(out, vector{ID: id, Op: "p384-ecdh", Secret: hex.EncodeToString(secret), PeerPublic: t.Public, Expected: expected})
		}
	}
	return out
}
