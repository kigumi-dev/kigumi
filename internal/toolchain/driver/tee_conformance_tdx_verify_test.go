package driver_test

import (
	"fmt"
	"strings"
)

const tdxVerifyPrelude = `
fn s(text: String) -> String {
    String.fromBytes(b(text)).expect("vector text")
}

fn anchored(r: tdx.VerificationResult) -> String {
    match r.status {
        tdx.Status.Anchored(tcb, appraisal) -> {
            let module = match &appraisal.tdxModule {
                Some(m) -> "${m.id}:${m.status.name()}"
                None -> "none"
            }
            let ids = appraisal.advisoryIds()
            let mut advisories = ""
            let mut i: usize = 0
            for i < ids.len() {
                advisories = if i == 0 { ids[i] } else { "${advisories},${ids[i]}" }
                i = i + 1
            }
            "ok status=anchored tcb=${tcb.name()} platform=${appraisal.platform.status.name()} qe=${appraisal.qe.status.name()} module=${module} date=${appraisal.tcbDate} advisories=${advisories}"
        }
        other -> "ok status=${other.name()}"
    }
}
`

// emitTdxPolicyVector covers the operations that go through Policy.production.
func emitTdxPolicyVector(v teeVector, quote string, blob func(string) string) (string, bool) {
	var body strings.Builder
	switch v.Op {
	case "attest-production":
		fmt.Fprintf(&body, `{
        let q = tdx.Quote.parse(%s).expect("vector quote")
        let mut policy = tdx.Policy.production("", None, tdx.ReportData.of(q.report.reportData).expect("report data"), q.report.mrTd, 0)
`, quote)
		if v.Accept == "signature-only" {
			body.WriteString("        policy.allowSignatureOnly = true\n")
		}
		fmt.Fprintf(&body, `        match tdx.verify(%s, &policy) {
            Ok(r) -> "ok status=${r.status.name()} debug=${p(r.claims.debug)}"
            Err(err) -> "error:${err.code.name()}"
        }
    }`, quote)
	case "tdx-verify":
		collateral := "None"
		if c := v.Collateral; c != nil {
			collateral = fmt.Sprintf(`Some(sgx.Collateral {
            tcbInfo: s(%s)
            tcbInfoIssuerChain: s(%s)
            qeIdentity: s(%s)
            qeIdentityIssuerChain: s(%s)
            pckCrl: b(%s)
            rootCaCrl: b(%s)
        })`, blob(c.TcbInfo), blob(c.TcbChain), blob(c.QeIdentity), blob(c.QeChain), blob(c.PckCrl), blob(c.RootCrl))
		}
		fmt.Fprintf(&body, `{
        let reportData = tdx.ReportData.of(b(%q)).expect("report data")
        let mut policy = tdx.Policy.production(s(%q), %s, reportData, b(%q), %d)
`, v.ReportData, v.Anchors, collateral, v.MrTd, v.Now)
		if v.Accept == "all" {
			body.WriteString("        policy.acceptedStatuses = sgx.Status.all()\n")
		}
		if v.MinEvaluation != 0 {
			fmt.Fprintf(&body, "        policy.minimumTcbEvaluationDataNumber = Some(%d)\n", v.MinEvaluation)
		}
		fmt.Fprintf(&body, `        match tdx.verify(%s, &policy) {
            Ok(r) -> anchored(r)
            Err(err) -> "error:${err.code.name()}"
        }
    }`, quote)
	default:
		return "", false
	}
	return body.String(), true
}
