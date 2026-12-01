package driver_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"
)

// tdxOracleVerify follows the anchored tdx.verify order after the vendor and
// quote signature: QE, PCK path, claims, CRLs, signed collateral, then the TCB.
func tdxOracleVerify(t *testing.T, blobs map[string]string, v teeVector, q *tdxOracleQuote) string {
	t.Helper()
	c := v.Collateral
	if c == nil {
		return "error:missing-collateral"
	}
	code, chain := q.qeVerdict(t)
	if code != "" {
		return "error:" + code
	}
	now := time.UnixMilli(v.Now)
	root := oracleSelfSignedAnchor(t, v.Anchors)
	roots, intermediates := x509.NewCertPool(), x509.NewCertPool()
	roots.AddCert(root)
	for _, cert := range chain[1:] {
		intermediates.AddCert(cert)
	}
	if _, err := chain[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediates, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
		var invalid x509.CertificateInvalidError
		if errors.As(err, &invalid) && invalid.Reason == x509.Expired {
			return "error:bad-pck-chain"
		}
		return "error:pck-chain-mismatch"
	}
	if hex.EncodeToString(q.td(520, 64)) != v.ReportData || hex.EncodeToString(q.td(136, 48)) != v.MrTd || q.td(120, 1)[0]&1 != 0 {
		return "error:policy-rejected"
	}
	switch {
	case len(chain) < 2 || len(chain) > 3 || chain[0].IsCA || !chain[1].IsCA || bytes.Equal(chain[1].RawSubject, chain[1].RawIssuer):
		return "error:bad-pck-chain"
	case len(chain) == 3 && !bytes.Equal(chain[2].RawTBSCertificate, root.RawTBSCertificate):
		return "error:pck-chain-mismatch"
	}
	rootCrl, code := tdxOracleCrl(oracleBlob(t, blobs, c.RootCrl), root, now)
	if code != "" {
		return code
	}
	pckCrl, code := tdxOracleCrl(oracleBlob(t, blobs, c.PckCrl), chain[1], now)
	if code != "" {
		return code
	}
	if code := tdxOracleRevoked(rootCrl, chain[1]); code != "" {
		return code
	}
	if code := tdxOracleRevoked(pckCrl, chain[0]); code != "" {
		return code
	}
	tcbChain, qeChain := oracleBlob(t, blobs, c.TcbChain), oracleBlob(t, blobs, c.QeChain)
	key, code := tdxOracleSigningKey(t, tcbChain, root, rootCrl, now)
	if code != "" {
		return code
	}
	tcbBody, tcbSig := oracleSigned(t, oracleBlob(t, blobs, c.TcbInfo), "tcbInfo")
	if !oracleSignatureValid(key, tcbBody, tcbSig) {
		return "error:collateral-signature-invalid"
	}
	tcb, code := decodeTdxOracleTcbInfo(tcbBody)
	if code != "" {
		return code
	}
	if now.After(tcb.NextUpdate) {
		return "error:collateral-expired"
	}
	if !bytes.Equal(qeChain, tcbChain) {
		if key, code = tdxOracleSigningKey(t, qeChain, root, rootCrl, now); code != "" {
			return code
		}
	}
	qeBody, qeSig := oracleSigned(t, oracleBlob(t, blobs, c.QeIdentity), "enclaveIdentity")
	if !oracleSignatureValid(key, qeBody, qeSig) {
		return "error:collateral-signature-invalid"
	}
	var qe struct {
		ID                      string
		NextUpdate              time.Time
		TcbEvaluationDataNumber uint32
		Mrsigner                string
		Isvprodid               uint16
	}
	if json.Unmarshal(qeBody, &qe) != nil {
		return "error:bad-qe-identity"
	}
	if now.After(qe.NextUpdate) {
		return "error:collateral-expired"
	}
	pck := oraclePckExtension(t, chain[0])
	if !strings.EqualFold(tcb.Fmspc, pck.fmspc) || !strings.EqualFold(tcb.PceID, pck.pceID) {
		return "error:tcb-info-mismatch"
	}
	if qe.ID != "TD_QE" {
		return "error:qe-identity-mismatch"
	}
	if min := v.MinEvaluation; min != 0 && (tcb.TcbEvaluationDataNumber < min || qe.TcbEvaluationDataNumber < min) {
		return "error:policy-rejected"
	}
	return tdxOracleTcb(t, q, tcb, qeBody, qe.Mrsigner, qe.Isvprodid, pck.platform, v.Accept)
}

func tdxOracleCrl(der []byte, issuer *x509.Certificate, now time.Time) (*x509.RevocationList, string) {
	crl, err := x509.ParseRevocationList(der)
	switch {
	case err != nil || crl.CheckSignatureFrom(issuer) != nil:
		return nil, "error:bad-crl"
	case now.Before(crl.ThisUpdate):
		return nil, "error:collateral-not-yet-valid"
	case now.After(crl.NextUpdate):
		return nil, "error:collateral-expired"
	}
	return crl, ""
}

func tdxOracleRevoked(crl *x509.RevocationList, cert *x509.Certificate) string {
	if !bytes.Equal(crl.RawIssuer, cert.RawIssuer) {
		return "error:bad-crl"
	}
	for _, entry := range crl.RevokedCertificateEntries {
		if entry.SerialNumber.Cmp(cert.SerialNumber) == 0 {
			return "error:certificate-revoked"
		}
	}
	return ""
}

// tdxOracleSigningKey follows the sgx signing chain rules: the TCB signing
// certificate then exactly the pinned root, unexpired and not revoked.
func tdxOracleSigningKey(t *testing.T, chain []byte, root *x509.Certificate, rootCrl *x509.RevocationList, now time.Time) (*ecdsa.PublicKey, string) {
	t.Helper()
	var certs []*x509.Certificate
	for block, rest := pem.Decode(chain); block != nil; block, rest = pem.Decode(rest) {
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, "error:bad-signing-chain"
		}
		certs = append(certs, cert)
	}
	if len(certs) != 2 || !bytes.Equal(certs[1].RawTBSCertificate, root.RawTBSCertificate) {
		return nil, "error:bad-signing-chain"
	}
	signer := certs[0]
	if !strings.Contains(signer.Subject.CommonName, "SGX TCB Signing") || len(signer.UnhandledCriticalExtensions) > 0 ||
		!bytes.Equal(signer.RawIssuer, root.RawSubject) || signer.CheckSignatureFrom(root) != nil {
		return nil, "error:bad-signing-chain"
	}
	if now.After(signer.NotAfter) {
		return nil, "error:collateral-expired"
	}
	if code := tdxOracleRevoked(rootCrl, signer); code != "" {
		return nil, code
	}
	key, ok := signer.PublicKey.(*ecdsa.PublicKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, "error:unsupported-algorithm"
	}
	return key, ""
}
