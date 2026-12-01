package main

import (
	"bytes"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

type vector struct {
	ID            string         `json:"id"`
	Op            string         `json:"op"`
	Expected      string         `json:"expected"`
	Hex           string         `json:"hex,omitempty"`
	MrTd          string         `json:"mrTd,omitempty"`
	Log           string         `json:"log,omitempty"`
	Rtmrs         []string       `json:"rtmrs,omitempty"`
	Quote         string         `json:"quote,omitempty"`
	Anchors       string         `json:"anchors,omitempty"`
	Now           int64          `json:"now,omitempty"`
	ReportData    string         `json:"reportData,omitempty"`
	Collateral    *collateralRef `json:"collateral,omitempty"`
	Accept        string         `json:"accept,omitempty"`
	MinEvaluation uint32         `json:"minEvaluation,omitempty"`
}

type suite struct {
	Primitive string            `json:"primitive"`
	Source    string            `json:"source"`
	Blobs     map[string]string `json:"blobs,omitempty"`
	Vectors   []vector          `json:"vectors"`
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

const (
	reportSize    = 1024
	cpuSvnOff     = 16
	tcbHashOff    = 32
	infoHashOff   = 80
	reportDataOff = 128
	macOff        = 224
	tcbInfoOff    = 256
	tcbInfoEnd    = 495
	tdInfoOff     = 512
	mrTdOff       = 528
	rtmrOff       = 720
)

var (
	cpuSvn     = decode("05030400000000000000000000000000")
	reportData = decode("97fe12df7252fedebf9af9b25bcd212f06bbbe9f7d12b6c41cb2e4b5e2f2c7dd6830503c40f64cc5b3590b3fe088385423744474028cca472928f281c538f310")
	mac        = decode("5545fca044056781705219141c3067171caa72fd555addbe78a8eedd25f35bb8")
	mrTd       = decode("5063bf258b05e87c347c3afa1eb823ee55e1b4b202c17fdce4c507fee39b9b6eef1b360aa68ebe0cf6e704885470eeb3")
	// RTMR0-2 are the replay of the `valid` log in rtmr_eventlog.json.
	rtmrs = [][]byte{
		decode("87db22bceffdedfb4893c71e82c16f72c3405824bf88fe3fb0d29988820df83a63059d86a1d6a36aeb973d701f09fcb0"),
		decode("0598ae5906b55970213589ea5d08a3d54efaee6f8333d71ed879085cbaf7be72b0fbea4f490312fa8ec570aa36eff68b"),
		decode("1eeb6482aa8e9f78d63bfcc444355072a3fbcfa80a234dfe66e86de8fe768831fc5e909fd47f40c2f803b321778f52f8"),
	}
)

func decode(value string) []byte { return must(hex.DecodeString(value)) }

func sum384(data string) []byte {
	digest := sha512.Sum384([]byte(data))
	return digest[:]
}

func report(version byte, attributes uint64) []byte {
	r := make([]byte, reportSize)
	r[0] = 0x81
	r[2] = version
	copy(r[cpuSvnOff:], cpuSvn)
	copy(r[reportDataOff:], reportData)
	copy(r[macOff:], mac)
	binary.LittleEndian.PutUint64(r[tcbInfoOff:], 1)
	copy(r[tcbInfoOff+8:], cpuSvn)
	copy(r[tcbInfoOff+24:], sum384("seam"))
	binary.LittleEndian.PutUint64(r[tdInfoOff:], attributes)
	binary.LittleEndian.PutUint64(r[tdInfoOff+8:], 0x602e7)
	copy(r[mrTdOff:], mrTd)
	for i, value := range rtmrs {
		copy(r[rtmrOff+48*i:], value)
	}
	tcbHash, infoHash := sha512.Sum384(r[tcbInfoOff:tcbInfoEnd]), sha512.Sum384(r[tdInfoOff:])
	copy(r[tcbHashOff:], tcbHash[:])
	copy(r[infoHashOff:], infoHash[:])
	return r
}

func with(data []byte, at int, value byte) []byte {
	out := append([]byte(nil), data...)
	out[at] = value
	return out
}

func reportSuite() suite {
	const septVeDisable = 1 << 28
	valid := report(0, septVeDisable)
	debug := report(0, septVeDisable|1)
	nonce := []byte("kigumi-attestation-nonce")
	nonceDigest := sha512.Sum512(nonce)
	ok := func(debug bool) string {
		return fmt.Sprintf("ok mrtd=%x debug=%t integrity=ok", mrTd, debug)
	}
	h := hex.EncodeToString
	return suite{
		Primitive: "tdx-report",
		Source:    "Deterministic local generator (generate.go) using the Intel TDX 1.5 REPORTMACSTRUCT/TEE_TCB_INFO/TDINFO layout and the TDX REPORTTYPE of ABI 348551-008US Table 3.49",
		Vectors: []vector{
			{ID: "report-data-nonce", Op: "report-data-nonce", Expected: "ok " + h(nonceDigest[:]), Hex: h(nonce)},
			{ID: "report-data-short", Op: "report-data", Expected: "error:bad-report-data", Hex: h([]byte("short"))},
			{ID: "valid", Op: "tdx-report", Expected: ok(false), Hex: h(valid)},
			{ID: "forged-mrtd", Op: "tdx-report", Expected: "error:bad-hash-binding", Hex: h(with(valid, mrTdOff, valid[mrTdOff]^1))},
			{ID: "reserved-byte", Op: "tdx-report", Expected: "error:bad-reserved", Hex: h(with(valid, 8, 1))},
			{ID: "bad-report-type", Op: "tdx-report", Expected: "error:bad-report-type", Hex: h(with(valid, 0, 1))},
			{ID: "reserved-attribute", Op: "tdx-report", Expected: "error:bad-attributes", Hex: h(with(valid, tdInfoOff, 2))},
			{ID: "truncated", Op: "tdx-report", Expected: "error:bad-length", Hex: h(valid[:reportSize-1])},
			{ID: "attest-valid", Op: "attest-report", Expected: "ok authenticated=false debug=false", Hex: h(valid), MrTd: h(mrTd)},
			{ID: "attest-wrong-mrtd", Op: "attest-report", Expected: "error:policy-rejected", Hex: h(valid), MrTd: h(sum384("other"))},
			{ID: "unsigned-requires-opt-in", Op: "attest-report-unsigned", Expected: "error:evidence-not-signed", Hex: h(valid)},
			{ID: "debug", Op: "tdx-report", Expected: ok(true), Hex: h(debug)},
			{ID: "attest-debug", Op: "attest-report", Expected: "error:policy-rejected", Hex: h(debug)},
			{ID: "version-1", Op: "tdx-report", Expected: ok(false), Hex: h(report(1, septVeDisable))},
			{ID: "type-sgx", Op: "tdx-report", Expected: "error:bad-report-type", Hex: h(with(valid, 0, 0))},
			{ID: "subtype", Op: "tdx-report", Expected: "error:bad-report-type", Hex: h(with(valid, 1, 1))},
			{ID: "version-2", Op: "tdx-report", Expected: "error:bad-report-type", Hex: h(with(valid, 2, 2))},
			{ID: "reserved-type-byte", Op: "tdx-report", Expected: "error:bad-report-type", Hex: h(with(valid, 3, 1))},
			{ID: "reserved-after-type", Op: "tdx-report", Expected: "error:bad-reserved", Hex: h(with(valid, 4, 1))},
			{ID: "bytes-valid", Op: "attest-bytes", Expected: "ok authenticated=false debug=false", Hex: h(valid), MrTd: h(mrTd)},
			{ID: "bytes-version-1", Op: "attest-bytes", Expected: "ok authenticated=false debug=false", Hex: h(report(1, septVeDisable)), MrTd: h(mrTd)},
			{ID: "bytes-truncated", Op: "attest-bytes", Expected: "error:evidence-invalid", Hex: h(valid[:reportSize-1])},
			{ID: "bytes-type-sgx", Op: "attest-bytes", Expected: "error:evidence-invalid", Hex: h(with(valid, 0, 0))},
		},
	}
}

func main() {
	check := flag.Bool("check", false, "check that the generated fixtures are current")
	dir := flag.String("dir", "testdata/conformance/tdx", "fixture directory")
	flag.Parse()
	w := newWorld()
	write(filepath.Join(*dir, "tdx_report.json"), reportSuite(), *check)
	write(filepath.Join(*dir, "tdx_quote.json"), quoteSuite(w, eventLog(*dir)), *check)
	write(filepath.Join(*dir, "tdx_verify.json"), verifySuite(w), *check)
}

func write(path string, file suite, check bool) {
	data := append(must(json.MarshalIndent(file, "", "  ")), '\n')
	if check {
		if current, err := os.ReadFile(path); err != nil || !bytes.Equal(data, current) {
			panic(fmt.Sprintf("stale fixture %s", path))
		}
	} else if err := os.WriteFile(path, data, 0o644); err != nil {
		panic(err)
	}
}

// eventLog is the `valid` log of rtmr_eventlog.json, whose replay the quotes' RTMRs carry.
func eventLog(dir string) []byte {
	var file suite
	if err := json.Unmarshal(must(os.ReadFile(filepath.Join(dir, "rtmr_eventlog.json"))), &file); err != nil {
		panic(err)
	}
	for _, v := range file.Vectors {
		if v.ID == "valid" {
			return decode(v.Hex)
		}
	}
	panic("rtmr_eventlog.json has no valid log")
}
