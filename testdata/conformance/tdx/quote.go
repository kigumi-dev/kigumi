package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/binary"
)

const (
	quoteHeaderSize = 48
	quoteBodySize   = 584
	qeReportSize    = 384
	septVeDisable   = 1 << 28
)

var (
	intelQeVendor = decode("939a7233f79c4ca9940a0db3957f0607")
	tdQeMrSigner  = decode("dc9e2a7c6f948f17474e34a7fc43ed030f7c1563f1babddf6340c82e0e54a8c5")
	quoteNonce    = bytes.Repeat([]byte{0x33}, 64)
	qeAuthData    = []byte("kigumi TDX QE authentication data")
)

// binding is how the QE report's REPORTDATA commits to the attestation key.
type binding int

const (
	intelBinding   binding = iota // SHA-256(key || auth data) || zero[32], as Intel TDQE writes it
	separateHashes                // SHA-256(key) || SHA-256(auth data), the old Kigumi reading
	nonZeroTail                   // Intel's digest with a non-zero second half
)

type quoteSpec struct {
	teeTcbSvn    []byte
	mrSignerSeam []byte
	seamAttrs    uint64
	tdAttrs      uint64
	qeSvn        uint16
	binding      binding
	chain        []byte
	pck          *ecdsa.PrivateKey
	forgeQuote   bool
	forgeQe      bool
	vendor       []byte
	version      uint16
	teeType      uint32
}

func (b binding) reportData(public, auth []byte) []byte {
	joined := sha256.Sum256(append(append([]byte(nil), public...), auth...))
	switch b {
	case separateHashes:
		key, data := sha256.Sum256(public), sha256.Sum256(auth)
		return append(key[:], data[:]...)
	case nonZeroTail:
		return append(joined[:], bytes.Repeat([]byte{0x01}, 32)...)
	}
	return append(joined[:], make([]byte, 32)...)
}

// tdBody lays out the 584-byte TD report body of a v4 quote.
func tdBody(spec quoteSpec) []byte {
	body := make([]byte, quoteBodySize)
	copy(body[0:], spec.teeTcbSvn)
	copy(body[16:], sum384("kigumi TDX fixture module"))
	copy(body[64:], spec.mrSignerSeam)
	binary.LittleEndian.PutUint64(body[112:], spec.seamAttrs)
	binary.LittleEndian.PutUint64(body[120:], spec.tdAttrs)
	binary.LittleEndian.PutUint64(body[128:], 0x602e7)
	copy(body[136:], mrTd)
	for i, value := range rtmrs {
		copy(body[328+48*i:], value)
	}
	copy(body[520:], quoteNonce)
	return body
}

func qeReport(spec quoteSpec, public []byte) []byte {
	r := make([]byte, qeReportSize)
	copy(r[0x30:], decode("15000000000000000700000000000000"))
	copy(r[0x40:], bytes.Repeat([]byte{0x55}, 32))
	copy(r[0x80:], tdQeMrSigner)
	binary.LittleEndian.PutUint16(r[0x100:], 2)
	binary.LittleEndian.PutUint16(r[0x102:], spec.qeSvn)
	copy(r[0x140:], spec.binding.reportData(public, qeAuthData))
	return r
}

func certification(kind uint16, value []byte) []byte {
	out := make([]byte, 6)
	binary.LittleEndian.PutUint16(out, kind)
	binary.LittleEndian.PutUint32(out[2:], uint32(len(value)))
	return append(out, value...)
}

// tdQuote builds a v4 TDX quote whose certification data is type 6: the QE
// report signed by `pck`, the QE auth data and the PEM chain as type 5.
func tdQuote(attest *ecdsa.PrivateKey, spec quoteSpec) []byte {
	if spec.version == 0 {
		spec.version = 4
	}
	if spec.teeType == 0 {
		spec.teeType = 0x81
	}
	header := make([]byte, quoteHeaderSize)
	binary.LittleEndian.PutUint16(header[0:], spec.version)
	binary.LittleEndian.PutUint16(header[2:], 2)
	binary.LittleEndian.PutUint32(header[4:], spec.teeType)
	copy(header[12:], intelQeVendor)
	if spec.vendor != nil {
		copy(header[12:], spec.vendor)
	}
	signed := append(header, tdBody(spec)...)
	quoteSig := sign(attest, signed)
	if spec.forgeQuote {
		quoteSig[0] ^= 1
	}
	public := elliptic.Marshal(elliptic.P256(), attest.X, attest.Y)[1:]
	report := qeReport(spec, public)
	qeSig := sign(spec.pck, report)
	if spec.forgeQe {
		qeSig[0] ^= 1
	}
	qe := append(append([]byte(nil), report...), qeSig...)
	qe = binary.LittleEndian.AppendUint16(qe, uint16(len(qeAuthData)))
	qe = append(qe, qeAuthData...)
	qe = append(qe, certification(5, spec.chain)...)
	data := append(append(quoteSig, public...), certification(6, qe)...)
	quote := binary.LittleEndian.AppendUint32(signed, uint32(len(data)))
	return append(quote, data...)
}
