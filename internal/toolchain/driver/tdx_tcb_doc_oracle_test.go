package driver_test

import (
	"encoding/json"
	"time"
)

// The oracle does not model JSON syntax strictness (duplicate members, escapes, floats) or CRL extension rules.

type tdxOracleLevel struct {
	Tcb struct {
		Sgx []struct{ Svn int } `json:"sgxtcbcomponents"`
		Pce int                 `json:"pcesvn"`
		Tdx json.RawMessage     `json:"tdxtcbcomponents"`
	} `json:"tcb"`
	TcbDate     time.Time `json:"tcbDate"`
	TcbStatus   string    `json:"tcbStatus"`
	AdvisoryIDs []string  `json:"advisoryIDs"`
	tdx         []int
}

type tdxOracleModuleLevel struct {
	Tcb         struct{ Isvsvn int } `json:"tcb"`
	TcbDate     time.Time            `json:"tcbDate"`
	TcbStatus   string               `json:"tcbStatus"`
	AdvisoryIDs []string             `json:"advisoryIDs"`
}

type tdxOracleModule struct {
	ID         string                 `json:"id"`
	Mrsigner   string                 `json:"mrsigner"`
	Attributes string                 `json:"attributes"`
	TcbLevels  []tdxOracleModuleLevel `json:"tcbLevels"`
}

type tdxOracleTcbInfo struct {
	ID                      string            `json:"id"`
	Version                 int               `json:"version"`
	NextUpdate              time.Time         `json:"nextUpdate"`
	Fmspc                   string            `json:"fmspc"`
	PceID                   string            `json:"pceId"`
	TcbType                 int               `json:"tcbType"`
	TcbEvaluationDataNumber uint32            `json:"tcbEvaluationDataNumber"`
	TdxModule               *tdxOracleModule  `json:"tdxModule"`
	Identities              []tdxOracleModule `json:"tdxModuleIdentities"`
	TcbLevels               []tdxOracleLevel  `json:"tcbLevels"`
}

func tdxOracleSvns(svns []struct{ Svn int }, limit int) ([]int, bool) {
	var out []int
	for _, s := range svns {
		if s.Svn < 0 || s.Svn > limit {
			return nil, false
		}
		out = append(out, s.Svn)
	}
	return out, len(out) == 16
}

// decodeTdxOracleTcbInfo follows sgx TcbInfo.fromSigned for a TDX document:
// member types and widths, the kind, the TDX members, then each level.
func decodeTdxOracleTcbInfo(body []byte) (tdxOracleTcbInfo, string) {
	const bad = "error:bad-tcb-info"
	var tcb tdxOracleTcbInfo
	if json.Unmarshal(body, &tcb) != nil {
		return tcb, bad
	}
	for _, l := range tcb.TcbLevels {
		if _, ok := tdxOracleSvns(l.Tcb.Sgx, 255); !ok || l.Tcb.Pce < 0 || l.Tcb.Pce > 65535 {
			return tcb, bad
		}
	}
	for _, identity := range tcb.Identities {
		for _, l := range identity.TcbLevels {
			if l.Tcb.Isvsvn < 0 || l.Tcb.Isvsvn > 65535 {
				return tcb, bad
			}
		}
	}
	switch {
	case tcb.Version != 2 && tcb.Version != 3:
		return tcb, bad
	case tcb.Version == 2 || tcb.ID == "SGX":
		return tcb, "error:tcb-info-mismatch"
	case tcb.ID != "TDX" || tcb.TdxModule == nil || (tcb.Identities != nil && len(tcb.Identities) == 0) || tcb.TcbType != 0 || len(tcb.TcbLevels) == 0:
		return tcb, bad
	}
	for i := range tcb.TcbLevels {
		var svns []struct{ Svn int }
		if json.Unmarshal(tcb.TcbLevels[i].Tcb.Tdx, &svns) != nil {
			return tcb, bad
		}
		tdx, ok := tdxOracleSvns(svns, 255)
		if !ok {
			return tcb, bad
		}
		tcb.TcbLevels[i].tdx = tdx
	}
	for _, identity := range tcb.Identities {
		if len(identity.TcbLevels) == 0 {
			return tcb, bad
		}
	}
	return tcb, ""
}

func tdxOracleDate(d time.Time) string { return d.UTC().Format("2006-01-02T15:04:05Z") }
