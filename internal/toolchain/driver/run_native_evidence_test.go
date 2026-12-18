package driver_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

func TestNativeTestBuildEvidenceRecording(t *testing.T) {
	m := loadReportingFixture(t)
	failure := errors.New("evidence destination unavailable")
	var evidence driver.NativeTestBuildEvidence
	var report driver.BuildReport
	var out, errOut bytes.Buffer
	code, err := driver.RunTestsReportingWith(m, driver.TestRunOptions{
		Filter: "ok one", JSON: true,
		Native: &driver.BuildOptions{Report: &report},
		NativeBuildEvidence: func(e driver.NativeTestBuildEvidence) error {
			evidence = e
			return failure
		},
	}, &out, &errOut)
	if code == 0 || !errors.Is(err, failure) {
		t.Fatalf("recording failure: code=%d err=%v stderr=%s", code, err, errOut.String())
	}
	if !strings.HasSuffix(evidence.ID, `main::"ok one"`) || evidence.File == "" || evidence.Line == 0 || evidence.Fingerprint.RuntimeAbi == "" || evidence.Fingerprint.Target == "" {
		t.Fatalf("incomplete build evidence: %+v", evidence)
	}
	if evidence.Build.SectionGC != report.SectionGC || evidence.Build.LTO != report.LTO {
		t.Fatal("caller build report was replaced")
	}
	if strings.Contains(out.String(), `"type":"testPass"`) || strings.Contains(out.String(), `"type":"suiteEnd"`) {
		t.Fatalf("failed evidence was reported complete: %s", out.String())
	}
	out.Reset()
	errOut.Reset()
	code, err = driver.RunTestsReportingWith(m, driver.TestRunOptions{Filter: "ok one", JSON: true, Native: &driver.BuildOptions{}}, &out, &errOut)
	if code != 0 || err != nil || !strings.Contains(out.String(), `"type":"testPass"`) || !strings.Contains(out.String(), `"type":"suiteEnd"`) {
		t.Fatalf("nil evidence callback changed the native run: code=%d err=%v stdout=%s stderr=%s", code, err, out.String(), errOut.String())
	}
}
