package driver_test

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// tdxOracleTcb follows QVL d12717e3: the TDX module identity check of
// QuoteVerifier, the QE identity, then tdxEvaluateTCB and convergeTcbStatuses.
func tdxOracleTcb(t *testing.T, q *tdxOracleQuote, tcb tdxOracleTcbInfo, qeBody []byte, qeSigner string, qeProdID uint16, pck []int, accept string) string {
	t.Helper()
	tee := q.td(0, 16)
	module := tcb.TdxModule
	if tee[1] > 0 {
		module = nil
		for i := range tcb.Identities {
			if strings.ToUpper(tcb.Identities[i].ID) == fmt.Sprintf("TDX_%02X", tee[1]) {
				module = &tcb.Identities[i]
			}
		}
	}
	if module == nil || !strings.EqualFold(module.Mrsigner, hex.EncodeToString(q.td(64, 48))) ||
		binary.LittleEndian.Uint64(q.td(112, 8)) != 0 || strings.Trim(module.Attributes, "0") != "" {
		return "error:tdx-module-mismatch"
	}
	if !tdxOracleQeMatches(t, q.report, qeBody, qeSigner, qeProdID) {
		return "error:qe-identity-mismatch"
	}
	_, qeLevels := oracleLevels(t, qeBody)
	qe := oracleSelect(qeLevels, []int{int(binary.LittleEndian.Uint16(q.report[0x102:]))})
	if qe == nil {
		return "error:tcb-not-supported"
	}
	levels := slices.Clone(tcb.TcbLevels)
	key := func(l tdxOracleLevel) []int {
		var k []int
		for _, s := range l.Tcb.Sgx {
			k = append(k, s.Svn)
		}
		k = append(k, l.Tcb.Pce)
		return append(k, l.tdx...)
	}
	slices.SortStableFunc(levels, func(a, b tdxOracleLevel) int { return slices.Compare(key(b), key(a)) })
	from := 0
	if tee[1] > 0 {
		from = 2
	}
	var platform *tdxOracleLevel
	for i, l := range levels {
		k := key(l)
		reached := true
		for j := 0; j < 17; j++ {
			reached = reached && pck[j] >= k[j]
		}
		for j := from; j < 16; j++ {
			reached = reached && int(tee[j]) >= k[17+j]
		}
		if reached {
			platform = &levels[i]
			break
		}
	}
	if platform == nil {
		return "error:tcb-not-supported"
	}
	moduleName, moduleStatus, date := "none", "", platform.TcbDate
	advisories := append(slices.Clone(platform.AdvisoryIDs), qe.advisories...)
	if tee[1] > 0 {
		found := false
		slices.SortStableFunc(module.TcbLevels, func(a, b tdxOracleModuleLevel) int { return b.Tcb.Isvsvn - a.Tcb.Isvsvn })
		for _, l := range module.TcbLevels {
			if int(tee[0]) >= l.Tcb.Isvsvn {
				if l.TcbStatus != "UpToDate" && l.TcbStatus != "OutOfDate" && l.TcbStatus != "Revoked" {
					return "error:tcb-not-supported"
				}
				found, moduleName, moduleStatus = true, module.ID+":"+oracleTcbNames[l.TcbStatus], l.TcbStatus
				advisories = append(advisories, l.AdvisoryIDs...)
				if l.TcbDate.Before(date) {
					date = l.TcbDate
				}
				break
			}
		}
		if !found {
			return "error:tcb-not-supported"
		}
	}
	status := oracleConverge(platform.TcbStatus, qe.status)
	if status != "revoked" && (moduleStatus == "Revoked" || moduleStatus == "OutOfDate") {
		status = oracleConverge(platform.TcbStatus, moduleStatus)
	}
	switch {
	case strings.HasPrefix(status, "error:"):
		return status
	case status == "revoked":
		return "error:tcb-revoked"
	case accept != "all" && status != "good":
		return "error:status-rejected"
	}
	if qeDate, err := time.Parse(time.RFC3339, qe.date); err != nil || qeDate.Before(date) {
		date = qeDate
	}
	return fmt.Sprintf("ok status=anchored tcb=%s platform=%s qe=%s module=%s date=%s advisories=%s", status,
		oracleTcbNames[platform.TcbStatus], oracleTcbNames[qe.status], moduleName, tdxOracleDate(date), strings.Join(advisories, ","))
}

func tdxOracleQeMatches(t *testing.T, report, qeBody []byte, signer string, prodID uint16) bool {
	t.Helper()
	var masks struct{ Miscselect, MiscselectMask, Attributes, AttributesMask string }
	if err := json.Unmarshal(qeBody, &masks); err != nil {
		t.Fatal(err)
	}
	masked := func(value []byte, maskHex, wantHex string) bool {
		mask, want := mustHex(t, maskHex), mustHex(t, wantHex)
		for i := range want {
			if value[i]&mask[i] != want[i] {
				return false
			}
		}
		return true
	}
	return masked(report[0x10:0x14], masks.MiscselectMask, masks.Miscselect) && masked(report[0x30:0x40], masks.AttributesMask, masks.Attributes) &&
		(signer == "" || strings.EqualFold(signer, hex.EncodeToString(report[0x80:0xa0]))) && binary.LittleEndian.Uint16(report[0x100:]) == prodID
}
