package main

import (
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

const pcsTime = "2006-01-02T15:04:05Z"

type componentJSON struct {
	Svn int `json:"svn"`
}

type levelTcbJSON struct {
	SgxComponents []componentJSON `json:"sgxtcbcomponents"`
	PceSvn        int             `json:"pcesvn"`
	TdxComponents []componentJSON `json:"tdxtcbcomponents,omitempty"`
}

type tcbLevelJSON struct {
	Tcb        levelTcbJSON `json:"tcb"`
	TcbDate    string       `json:"tcbDate"`
	TcbStatus  string       `json:"tcbStatus"`
	AdvisoryID []string     `json:"advisoryIDs,omitempty"`
}

type tdxModuleJSON struct {
	Mrsigner       string `json:"mrsigner"`
	Attributes     string `json:"attributes"`
	AttributesMask string `json:"attributesMask"`
}

type isvSvnJSON struct {
	IsvSvn int `json:"isvsvn"`
}

type identityLevelJSON struct {
	Tcb        isvSvnJSON `json:"tcb"`
	TcbDate    string     `json:"tcbDate"`
	TcbStatus  string     `json:"tcbStatus"`
	AdvisoryID []string   `json:"advisoryIDs,omitempty"`
}

type tdxModuleIdentityJSON struct {
	ID string `json:"id"`
	tdxModuleJSON
	TcbLevels []identityLevelJSON `json:"tcbLevels"`
}

type tcbInfoJSON struct {
	ID                      string                  `json:"id"`
	Version                 int                     `json:"version"`
	IssueDate               string                  `json:"issueDate"`
	NextUpdate              string                  `json:"nextUpdate"`
	Fmspc                   string                  `json:"fmspc"`
	PceID                   string                  `json:"pceId"`
	TcbType                 int                     `json:"tcbType"`
	TcbEvaluationDataNumber int                     `json:"tcbEvaluationDataNumber"`
	TdxModule               *tdxModuleJSON          `json:"tdxModule,omitempty"`
	TdxModuleIdentities     []tdxModuleIdentityJSON `json:"tdxModuleIdentities,omitempty"`
	TcbLevels               []tcbLevelJSON          `json:"tcbLevels"`
}

type qeIdentityJSON struct {
	ID                      string              `json:"id"`
	Version                 int                 `json:"version"`
	IssueDate               string              `json:"issueDate"`
	NextUpdate              string              `json:"nextUpdate"`
	TcbEvaluationDataNumber int                 `json:"tcbEvaluationDataNumber"`
	Miscselect              string              `json:"miscselect"`
	MiscselectMask          string              `json:"miscselectMask"`
	Attributes              string              `json:"attributes"`
	AttributesMask          string              `json:"attributesMask"`
	Mrsigner                string              `json:"mrsigner"`
	IsvProdID               int                 `json:"isvprodid"`
	TcbLevels               []identityLevelJSON `json:"tcbLevels"`
}

type level struct {
	sgx, tdx   [16]byte
	pceSvn     int
	status     string
	date       time.Time
	advisories []string
}

type identityLevel struct {
	isvSvn     int
	status     string
	date       time.Time
	advisories []string
}

func upperHex(b []byte) string { return strings.ToUpper(hex.EncodeToString(b)) }

func components(svns [16]byte) []componentJSON {
	out := make([]componentJSON, 0, len(svns))
	for _, svn := range svns {
		out = append(out, componentJSON{Svn: int(svn)})
	}
	return out
}

func identityLevels(levels []identityLevel) []identityLevelJSON {
	var out []identityLevelJSON
	for _, l := range levels {
		out = append(out, identityLevelJSON{Tcb: isvSvnJSON{IsvSvn: l.isvSvn}, TcbDate: l.date.Format(pcsTime), TcbStatus: l.status, AdvisoryID: l.advisories})
	}
	return out
}

func tcbLevels(levels []level, withTdx bool) []tcbLevelJSON {
	var out []tcbLevelJSON
	for _, l := range levels {
		tcb := levelTcbJSON{SgxComponents: components(l.sgx), PceSvn: l.pceSvn}
		if withTdx {
			tcb.TdxComponents = components(l.tdx)
		}
		out = append(out, tcbLevelJSON{Tcb: tcb, TcbDate: l.date.Format(pcsTime), TcbStatus: l.status, AdvisoryID: l.advisories})
	}
	return out
}

// signedDocument signs the compact body as PCS publishes it; `edit` changes the body after signing.
func signedDocument(key string, body any, by *ecdsa.PrivateKey, edit func([]byte) []byte) []byte {
	raw := must(json.Marshal(body))
	signature := hex.EncodeToString(sign(by, raw))
	if edit != nil {
		raw = edit(raw)
	}
	return []byte(`{"` + key + `":` + string(raw) + `,"signature":"` + signature + `"}`)
}

// signedEdited signs the body after `edit`, for members the JSON types cannot express.
func signedEdited(key string, body any, by *ecdsa.PrivateKey, edit func([]byte) []byte) []byte {
	raw := edit(must(json.Marshal(body)))
	return []byte(`{"` + key + `":` + string(raw) + `,"signature":"` + hex.EncodeToString(sign(by, raw)) + `"}`)
}
