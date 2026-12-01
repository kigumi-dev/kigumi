package driver_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// An independent Go reading of the v4 layout, the TDQE binding and QVL's TDX
// rules; every quote vector's expected string is derived here and compared.

type tdxOracleQuote struct {
	raw, key, report, qeSignature, auth, chain []byte
	quoteOk                                    bool
}

var tdxOracleIntelVendor, _ = hex.DecodeString("939a7233f79c4ca9940a0db3957f0607")

// parseTdxOracleQuote follows tdx.Quote.parse; it returns the refusal code or the quote.
func parseTdxOracleQuote(data []byte) (*tdxOracleQuote, string) {
	const body = 48 + 584
	switch {
	case len(data) < body+4:
		return nil, "bad-length"
	case binary.LittleEndian.Uint16(data) != 4:
		return nil, "unsupported-version"
	case binary.LittleEndian.Uint16(data[2:]) != 2:
		return nil, "bad-key-type"
	case binary.LittleEndian.Uint32(data[4:]) != 0x81:
		return nil, "bad-tee-type"
	case int(binary.LittleEndian.Uint32(data[body:])) != len(data)-body-4:
		return nil, "bad-length"
	case binary.LittleEndian.Uint64(data[48+120:])&^(1|1<<28|1<<30|1<<31) != 0:
		return nil, "bad-attributes"
	}
	sig := data[body+4:]
	if len(sig) < 134+456 || binary.LittleEndian.Uint16(sig[128:]) != 6 || int(binary.LittleEndian.Uint32(sig[130:])) != len(sig)-134 {
		return nil, "bad-certification-data"
	}
	qe := sig[134:]
	authLen := int(binary.LittleEndian.Uint16(qe[448:]))
	if 450+authLen+6 > len(qe) {
		return nil, "bad-certification-data"
	}
	inner := qe[450+authLen:]
	if binary.LittleEndian.Uint16(inner) != 5 || int(binary.LittleEndian.Uint32(inner[2:])) != len(inner)-6 {
		return nil, "bad-certification-data"
	}
	q := &tdxOracleQuote{raw: data, key: sig[64:128], report: qe[:384], qeSignature: qe[384:448], auth: qe[450 : 450+authLen], chain: inner[6:]}
	x, y := elliptic.Unmarshal(elliptic.P256(), append([]byte{4}, q.key...))
	q.quoteOk = x != nil && sgxRawSignature(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, data[:body], sig[:64])
	return q, ""
}

func (q *tdxOracleQuote) td(at int, n int) []byte { return q.raw[48+at : 48+at+n] }

// qeVerdict follows sgx.verifyQe: report fields, binding, chain, leaf key, signature.
func (q *tdxOracleQuote) qeVerdict(t *testing.T) (string, []*x509.Certificate) {
	t.Helper()
	r := q.report
	for _, reserved := range [][2]int{{0x14, 28}, {0x60, 32}, {0xA0, 96}, {0x104, 60}} {
		if !bytes.Equal(r[reserved[0]:reserved[0]+reserved[1]], make([]byte, reserved[1])) {
			return "bad-reserved", nil
		}
	}
	if binary.LittleEndian.Uint32(r[0x10:])&^1 != 0 {
		return "bad-misc-select", nil
	}
	digest := sha256.Sum256(append(append([]byte(nil), q.key...), q.auth...))
	if !bytes.Equal(r[320:], append(digest[:], make([]byte, 32)...)) {
		return "qe-report-mismatch", nil
	}
	if len(q.chain) == 0 || !utf8.Valid(q.chain) {
		return "bad-pck-chain", nil
	}
	var certs []*x509.Certificate
	for block, rest := pem.Decode(q.chain); block != nil; block, rest = pem.Decode(rest) {
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		if key, ok := cert.PublicKey.(*ecdsa.PublicKey); !ok || key.Curve != elliptic.P256() {
			return "unsupported-algorithm", nil
		}
		certs = append(certs, cert)
	}
	if len(certs) == 0 {
		return "bad-pck-chain", nil
	}
	if !sgxRawSignature(certs[0].PublicKey.(*ecdsa.PublicKey), r, q.qeSignature) {
		return "signature-invalid", nil
	}
	return "", certs
}

func tdxOracleExpect(t *testing.T, blobs map[string]string, v teeVector, validLog string) string {
	t.Helper()
	data := mustHex(t, v.Hex)
	if v.Quote != "" {
		data = oracleBlob(t, blobs, v.Quote)
	}
	q, refused := parseTdxOracleQuote(data)
	if refused == "" && !q.quoteOk {
		refused = "signature-invalid"
	}
	switch v.Op {
	case "tdx-quote":
		if refused != "" {
			return "error:" + refused
		}
		return fmt.Sprintf("ok mrtd=%x debug=%t rtmr0=%x", q.td(136, 48), q.td(120, 1)[0]&1 != 0, q.td(328, 48))
	case "tdx-quote-qe":
		if refused != "" && refused != "signature-invalid" {
			return "error:" + refused
		}
		if code, _ := q.qeVerdict(t); code != "" {
			return "error:" + code
		}
		return "ok"
	}
	switch {
	case refused != "" && q == nil:
		return "error:evidence-invalid"
	case !bytes.Equal(q.raw[12:28], tdxOracleIntelVendor):
		return "error:policy-rejected"
	case refused != "":
		return "error:evidence-invalid"
	}
	debug := q.td(120, 1)[0]&1 != 0
	switch v.Op {
	case "attest-quote", "attest-bytes":
		if (v.MrTd != "" && v.MrTd != hex.EncodeToString(q.td(136, 48))) || debug {
			return "error:policy-rejected"
		}
		if v.Op == "attest-bytes" {
			return "ok authenticated=true debug=false"
		}
		return "ok status=signature-only debug=false"
	case "attest-production":
		if v.Accept != "signature-only" {
			return "error:missing-collateral"
		}
		return "ok status=signature-only debug=false"
	case "attest-quote-rtmr":
		if v.Rtmrs[0] != hex.EncodeToString(q.td(328, 48)) {
			return "error:policy-rejected"
		}
		return "ok"
	case "attest-quote-log":
		if v.Log != validLog {
			return "error:event-log-mismatch"
		}
		return "ok status=signature-only"
	case "tdx-verify":
		return tdxOracleVerify(t, blobs, v, q)
	}
	t.Fatalf("the oracle has no reading of op %s", v.Op)
	return ""
}

func TestTdxFixtureOracle(t *testing.T) {
	corpus := loadTeeCorpus(t, tdxPlatform)
	validLog, replay := tdxOracleEventLog(t, corpus)
	checked := 0
	for _, suite := range corpus.Suites {
		if suite.Primitive == "tdx-report" || suite.Primitive == "rtmr-eventlog" {
			continue
		}
		for _, v := range suite.Vectors {
			t.Run(suite.Primitive+"/"+v.ID, func(t *testing.T) {
				if v.Op == "attest-quote-log" && v.Log == validLog {
					quote := oracleBlob(t, suite.Blobs, v.Quote)
					if !strings.HasPrefix(replay, "rtmr0="+hex.EncodeToString(quote[48+328:48+376])) {
						t.Fatal("the quote's RTMR0 is not the valid log's replay")
					}
				}
				if got := tdxOracleExpect(t, suite.Blobs, v, validLog); got != v.Expected {
					t.Fatalf("oracle = %q, fixture = %q", got, v.Expected)
				}
			})
			checked++
		}
	}
	if checked < 70 {
		t.Fatalf("only %d TDX vectors reached the oracle", checked)
	}
}

// The quote suite's event logs are compared with the eventlog suite's `valid`
// log, whose replay that suite pins; the oracle does not replay TCG logs itself.
func tdxOracleEventLog(t *testing.T, corpus *teeManifest) (log, replay string) {
	t.Helper()
	for _, suite := range corpus.Suites {
		for _, v := range suite.Vectors {
			if suite.Primitive == "rtmr-eventlog" && v.ID == "valid" {
				return v.Hex, v.Expected
			}
		}
	}
	t.Fatal("rtmr-eventlog has no valid log")
	return "", ""
}
