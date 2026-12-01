package driver_test

import (
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha512"
	"encoding/asn1"
	"encoding/hex"
	"fmt"
	"math/big"
	"math/rand/v2"
	"strings"
	"testing"
)

type p384Case struct {
	id, public, message, signature string
	want                           bool
}

// p384OracleCases are 200 crypto/ecdsa signatures under random keys, every
// fourth one corrupted in the message, r, s or the key; crypto/ecdsa decides.
func p384OracleCases(t *testing.T) []p384Case {
	t.Helper()
	rng := rand.New(rand.NewChaCha8([32]byte{'p', '3', '8', '4'}))
	var cases []p384Case
	for i := range 200 {
		seed := make([]byte, 48)
		for j := range seed {
			seed[j] = byte(rng.Uint32())
		}
		priv, err := ecdsa.ParseRawPrivateKey(elliptic.P384(), seed)
		if err != nil {
			t.Fatal(err)
		}
		message := make([]byte, rng.IntN(200))
		for j := range message {
			message[j] = byte(rng.Uint32())
		}
		digest := sha512.Sum384(message)
		der, err := priv.Sign(nil, digest[:], crypto.SHA384)
		if err != nil {
			t.Fatal(err)
		}
		var rs struct{ R, S *big.Int }
		if _, err := asn1.Unmarshal(der, &rs); err != nil {
			t.Fatal(err)
		}
		r, s := rs.R, rs.S
		public, err := priv.PublicKey.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		switch i % 16 {
		case 3:
			message = append(message, 1)
		case 7:
			r = new(big.Int).Add(r, big.NewInt(1))
		case 11:
			s = new(big.Int).Xor(s, big.NewInt(1<<5))
		case 15:
			other, err := ecdsa.ParseRawPrivateKey(elliptic.P384(), append(seed[1:], 7))
			if err != nil {
				t.Fatal(err)
			}
			public, _ = other.PublicKey.Bytes()
		}
		key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P384(), public)
		if err != nil {
			t.Fatal(err)
		}
		check := sha512.Sum384(message)
		signature := append(r.FillBytes(make([]byte, 48)), s.FillBytes(make([]byte, 48))...)
		cases = append(cases, p384Case{
			id: fmt.Sprintf("verify-%d", i), public: hex.EncodeToString(public), message: hex.EncodeToString(message),
			signature: hex.EncodeToString(signature), want: ecdsa.Verify(key, check[:], r, s),
		})
	}
	return cases
}

func p384OracleProgram(cases []p384Case, secrets, peers []string) string {
	var b strings.Builder
	b.WriteString("import hex from std/encoding/hex\nimport p384 from std/crypto/p384\nimport secret from std/secret\n\n")
	b.WriteString("fn b(text: String) -> Bytes {\n    hex.decode(text).expect(\"hex\")\n}\n\n")
	b.WriteString("fn show(value: Bytes) -> String {\n    hex.encode(value)\n}\n\nfn main() -> Void! {\n")
	for i, c := range cases {
		emitResultBool(&b, c.id, i, fmt.Sprintf("p384.verifyMessage(b(%q), b(%q), b(%q))", c.public, c.message, c.signature))
	}
	for i := range secrets {
		at := len(cases) + 2*i
		emitResultBytes(&b, fmt.Sprintf("sign-%d", i), at, fmt.Sprintf("p384.signMessage(&secret.SecretBuffer.fromBytes(b(%q)), b(%q))", secrets[i], secrets[i]))
		emitResultBytes(&b, fmt.Sprintf("ecdh-%d", i), at+1, fmt.Sprintf("p384.sharedSecret(b(%q), b(%q))", secrets[i], peers[i]))
	}
	b.WriteString("}\n")
	return b.String()
}

// TestP384Oracle checks std/crypto/p384 against crypto/ecdsa and crypto/ecdh;
// the VM runs the first few verifications and the native binary everything.
func TestP384Oracle(t *testing.T) {
	cases := p384OracleCases(t)
	rng := rand.New(rand.NewChaCha8([32]byte{'e', 'c', 'd', 'h'}))
	var secrets, peers []string
	var privs []*ecdh.PrivateKey
	var shared []string
	for range 8 {
		seed := make([]byte, 48)
		for j := range seed {
			seed[j] = byte(rng.Uint32())
		}
		priv, err := ecdh.P384().NewPrivateKey(seed)
		if err != nil {
			t.Fatal(err)
		}
		peerSeed := make([]byte, 48)
		for j := range peerSeed {
			peerSeed[j] = byte(rng.Uint32())
		}
		peer, err := ecdh.P384().NewPrivateKey(peerSeed)
		if err != nil {
			t.Fatal(err)
		}
		secret, err := priv.ECDH(peer.PublicKey())
		if err != nil {
			t.Fatal(err)
		}
		secrets = append(secrets, hex.EncodeToString(seed))
		peers = append(peers, hex.EncodeToString(peer.PublicKey().Bytes()))
		privs = append(privs, priv)
		shared = append(shared, hex.EncodeToString(secret))
	}

	vmRoot, vmModule := loadCryptoProgram(t, p384OracleProgram(cases[:4], nil, nil))
	vm := runCryptoProgram(t, vmRoot, vmModule)
	for _, c := range cases[:4] {
		if got := vm[c.id]; got != fmt.Sprint(c.want) {
			t.Errorf("vm %s = %q, want %v", c.id, got, c.want)
		}
	}
	if testCompiler().CCompiler() == nil {
		t.Skip("native engine skipped: no C compiler")
	}
	root, m := loadCryptoProgram(t, p384OracleProgram(cases, secrets, peers))
	native := buildAndRunCryptoNative(t, root, m)
	for _, c := range cases {
		if got := native[c.id]; got != fmt.Sprint(c.want) {
			t.Errorf("native %s = %q, want %v", c.id, got, c.want)
		}
	}
	for i, priv := range privs {
		raw, err := hex.DecodeString(native[fmt.Sprintf("sign-%d", i)])
		if err != nil || len(raw) != 96 {
			t.Fatalf("sign-%d = %q", i, native[fmt.Sprintf("sign-%d", i)])
		}
		key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P384(), priv.PublicKey().Bytes())
		if err != nil {
			t.Fatal(err)
		}
		message, _ := hex.DecodeString(secrets[i])
		digest := sha512.Sum384(message)
		if !ecdsa.Verify(key, digest[:], new(big.Int).SetBytes(raw[:48]), new(big.Int).SetBytes(raw[48:])) {
			t.Errorf("crypto/ecdsa rejects Kigumi signature sign-%d", i)
		}
		if got := native[fmt.Sprintf("ecdh-%d", i)]; got != shared[i] {
			t.Errorf("ecdh-%d = %q, want %q", i, got, shared[i])
		}
	}
}
