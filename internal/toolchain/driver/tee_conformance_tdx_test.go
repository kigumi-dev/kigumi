package driver_test

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

var tdxPlatform = &teePlatform{
	name:     "tdx",
	dir:      "tdx",
	imports:  []string{"tdx from std/tee/tdx", "hex from std/encoding/hex"},
	prelude:  tdxPrelude,
	validate: validateTdxVector,
	emit:     emitTdxVector,
}

func TestTdxConformance(t *testing.T) {
	runTeeConformance(t, tdxPlatform)
}

func TestTdxFixtureGeneration(t *testing.T) {
	cmd := exec.Command("go", "run", "./testdata/conformance/tdx", "--check")
	cmd.Dir = "../../.."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate --check: %v\n%s", err, out)
	}
}

const tdxPrelude = `
fn b(text: String) -> Bytes {
    hex.decode(text).expect("vector hex")
}

fn p(flag: Bool) -> String {
    if flag { "true" } else { "false" }
}

fn basePolicy() -> tdx.Policy {
    tdx.Policy {
        requireReportData: None
        requireMrTd: None
        requireRtmr: Array.empty()
        rejectDebug: true
        allowUnauthenticated: false
    }
}

fn policyFor(mrTd: String) -> tdx.Policy {
    let mut policy = basePolicy()
    policy.allowUnauthenticated = true
    if mrTd != "" {
        policy.requireMrTd = Some(b(mrTd))
    }
    policy
}

fn authenticated(status: tdx.Status) -> String {
    match status {
        tdx.Status.Unauthenticated -> "false"
        tdx.Status.SignatureOnly -> "true"
    }
}

fn quoteResult(q: tdx.Quote, prefix: String) -> String {
    "${prefix} mrtd=${hex.encode(q.report.mrTd)} debug=${p((q.report.attributes & 1) != 0)} rtmr0=${hex.encode(q.report.rtmr[0])}"
}

fn reg(rtmr: &tdx.Rtmr, index: usize) -> String {
    hex.encode(rtmr.value(index).expect("rtmr"))
}
`

func validateTdxVector(v *teeVector) error {
	switch v.Op {
	case "tdx-report", "tdx-quote", "tdx-quote-qe", "attest-report", "attest-report-unsigned", "attest-quote",
		"attest-bytes", "report-data", "report-data-nonce":
		if v.Hex == "" {
			return fmt.Errorf("needs a hex input")
		}
	case "attest-quote-log":
		if v.Hex == "" || v.Log == "" {
			return fmt.Errorf("needs a quote and an event log")
		}
	case "eventlog-replay":
		if v.Hex == "" {
			return fmt.Errorf("needs an event log")
		}
	case "eventlog-verify":
		if v.Hex == "" || len(v.Rtmrs) != 4 {
			return fmt.Errorf("needs an event log and four RTMR values")
		}
	case "attest-quote-rtmr":
		if v.Hex == "" || len(v.Rtmrs) != 1 {
			return fmt.Errorf("needs a quote and one RTMR value")
		}
	default:
		return fmt.Errorf("unsupported operation %q", v.Op)
	}
	return nil
}

func emitTdxVector(b *strings.Builder, v teeVector, idx int) {
	hexArg, emit := teeEmitters(b, idx)
	switch v.Op {
	case "tdx-report":
		emit(fmt.Sprintf(`match tdx.TdReport.parse(%s) {
        Ok(report) -> {
            let mrtd = hex.encode(report.tdInfo.mrTd)
            let debug = (report.tdInfo.attributes & 1) != 0
            match report.checkIntegrity() {
                Ok(_) -> "ok mrtd=${mrtd} debug=${p(debug)} integrity=ok"
                Err(err) -> "error:${err.code.name()}"
            }
        }
        Err(err) -> "error:${err.code.name()}"
    }`, hexArg(v.Hex)))
	case "attest-report-unsigned":
		emit(fmt.Sprintf(`match tdx.TdReport.parse(%s) {
        Ok(report) -> match tdx.verifyReport(report, &basePolicy()) {
            Ok(r) -> "ok authenticated=${authenticated(r.status)} debug=${p(r.claims.debug)}"
            Err(err) -> "error:${err.code.name()}"
        }
        Err(err) -> "error:${err.code.name()}"
    }`, hexArg(v.Hex)))
	case "tdx-quote":
		emit(fmt.Sprintf(`match tdx.Quote.parse(%s) {
        Ok(q) -> match q.verifySignature() {
            Ok(_) -> quoteResult(q, "ok")
            Err(err) -> "error:${err.code.name()}"
        }
        Err(err) -> "error:${err.code.name()}"
    }`, hexArg(v.Hex)))
	case "tdx-quote-qe":
		emit(fmt.Sprintf(`match tdx.Quote.parse(%s) {
        Ok(q) -> match q.verifyQeSignature() {
            Ok(_) -> "ok"
            Err(err) -> "error:${err.code.name()}"
        }
        Err(err) -> "error:${err.code.name()}"
    }`, hexArg(v.Hex)))
	case "attest-report":
		emit(fmt.Sprintf(`match tdx.TdReport.parse(%s) {
        Ok(report) -> {
            let policy = policyFor(%q)
            match tdx.verifyReport(report, &policy) {
                Ok(r) -> "ok authenticated=${authenticated(r.status)} debug=${p(r.claims.debug)}"
                Err(err) -> "error:${err.code.name()}"
            }
        }
        Err(err) -> "error:${err.code.name()}"
    }`, hexArg(v.Hex), v.MrTd))
	case "attest-quote":
		emit(fmt.Sprintf(`match tdx.Quote.parse(%s) {
        Ok(q) -> {
            let policy = policyFor(%q)
            match tdx.verifyQuote(q, &policy) {
                Ok(r) -> "ok authenticated=${authenticated(r.status)} debug=${p(r.claims.debug)}"
                Err(err) -> "error:${err.code.name()}"
            }
        }
        Err(err) -> "error:${err.code.name()}"
    }`, hexArg(v.Hex), v.MrTd))
	case "attest-quote-log":
		emit(fmt.Sprintf(`match tdx.Quote.parse(%s) {
        Ok(q) -> match tdx.EventLog.parse(%s) {
            Ok(log) -> {
                let policy = policyFor(%q)
                match tdx.verifyQuoteWithLog(q, log, &policy) {
                    Ok(r) -> "ok authenticated=${authenticated(r.status)}"
                    Err(err) -> "error:${err.code.name()}"
                }
            }
            Err(err) -> "error:${err.code.name()}"
        }
        Err(err) -> "error:${err.code.name()}"
    }`, hexArg(v.Hex), hexArg(v.Log), v.MrTd))
	case "eventlog-replay":
		emit(fmt.Sprintf(`match tdx.EventLog.parse(%s) {
        Ok(log) -> match log.replay() {
            Ok(rtmr) -> "rtmr0=${reg(&rtmr, 0)} rtmr1=${reg(&rtmr, 1)} rtmr2=${reg(&rtmr, 2)} rtmr3=${reg(&rtmr, 3)}"
            Err(err) -> "error:${err.code.name()}"
        }
        Err(err) -> "error:${err.code.name()}"
    }`, hexArg(v.Hex)))
	case "eventlog-verify":
		values := make([]string, 0, 4)
		for _, h := range v.Rtmrs {
			values = append(values, hexArg(h))
		}
		emit(fmt.Sprintf(`match tdx.EventLog.parse(%s) {
        Ok(log) -> match log.replay() {
            Ok(rtmr) -> {
                let expected = Array.of(%s)
                match rtmr.verify(&expected) {
                    Ok(_) -> "ok"
                    Err(err) -> "error:${err.code.name()}"
                }
            }
            Err(err) -> "error:${err.code.name()}"
        }
        Err(err) -> "error:${err.code.name()}"
    }`, hexArg(v.Hex), strings.Join(values, ", ")))
	case "report-data":
		emit(fmt.Sprintf(`match tdx.ReportData.of(%s) {
        Ok(rd) -> "ok ${hex.encode(rd.bytes)}"
        Err(err) -> "error:${err.code.name()}"
    }`, hexArg(v.Hex)))
	case "report-data-nonce":
		emit(fmt.Sprintf(`"ok ${hex.encode(tdx.ReportData.fromNonce(%s).bytes)}"`, hexArg(v.Hex)))
	case "attest-quote-rtmr":
		emit(fmt.Sprintf(`match tdx.Quote.parse(%s) {
        Ok(q) -> {
            let mut policy = basePolicy()
            policy.requireRtmr = Array.of(tdx.RtmrRule {
                index: 0
                value: b(%q)
            })
            match tdx.verifyQuote(q, &policy) {
                Ok(_) -> "ok"
                Err(err) -> "error:${err.code.name()}"
            }
        }
        Err(err) -> "error:${err.code.name()}"
    }`, hexArg(v.Hex), v.Rtmrs[0]))
	case "attest-bytes":
		emit(fmt.Sprintf(`{
        let policy = policyFor(%q)
        match tdx.verify(%s, &policy) {
            Ok(r) -> "ok authenticated=${authenticated(r.status)} debug=${p(r.claims.debug)}"
            Err(err) -> "error:${err.code.name()}"
        }
    }`, v.MrTd, hexArg(v.Hex)))
	}
}
