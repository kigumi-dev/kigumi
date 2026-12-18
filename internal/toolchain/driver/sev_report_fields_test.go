package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kigumi/internal/toolchain/driver"
)

const sevReportFieldsProgram = `import sev from std/tee/sev

fn reportResult(version: u8, platform: u8, key: u8) -> String {
    let mut raw = ByteBuffer.tryNew(sev.reportSize).expect("report buffer")
    raw.set(0x00, version)
    raw.set(0x0A, 2)
    raw.set(0x34, 1)
    raw.set(0x38, 1)
    raw.set(0x40, platform)
    raw.set(0x48, key)
    if (key & 2) == 0 {
        raw.set(sev.reportSignatureOffset, 1)
        raw.set(sev.reportSignatureOffset + 72, 1)
    }
    match sev.parseReport(raw.freeze()) {
        Ok(_) -> "ok"
        Err(error) -> error.message()
    }
}

fn main() -> Void! {
    let platforms: [u64; 7] = [0, 0x3F, 0x80, 0xBF, 0x40, 0xFF, 0x100]
    for platform in &platforms {
        print "platform=${platform}:${sev.platformInfoIsValid(platform)}"
    }
    let keys: [u32; 11] = [0, 4, 28, 3, 31, 8, 12, 16, 20, 24, 32]
    for key in &keys {
        print "key=${key}:${sev.keyInfoIsValid(key)}"
    }
    let versions: [u8; 4] = [2, 3, 4, 5]
    for version in &versions {
        print reportResult(version, 0xBF, 0)
        print reportResult(version, 0, 4)
        print reportResult(version, 0, 30)
        print reportResult(version, 0x40, 0)
        print reportResult(version, 0, 8)
        print reportResult(version, 0, 10)
        print reportResult(version, 0, 28)
    }
}
`

func TestSevSupportedReportFields(t *testing.T) {
	want := "platform=0:true\nplatform=63:true\nplatform=128:true\nplatform=191:true\n" +
		"platform=64:false\nplatform=255:false\nplatform=256:false\n" +
		"key=0:true\nkey=4:true\nkey=28:true\nkey=3:true\nkey=31:true\n" +
		"key=8:false\nkey=12:false\nkey=16:false\nkey=20:false\nkey=24:false\nkey=32:false\n" +
		strings.Repeat("ok\nok\nok\nsnp: reserved bytes are not zero in platform info\n"+
			"snp: malformed key info\nsnp: malformed key info\nsnp: forged or inconsistent signing key selection\n", 4)
	for _, engine := range []struct {
		name string
		run  func(*testing.T, string, time.Duration) string
	}{
		{"vm", runGeneratedVM},
		{"native", runGeneratedAOT},
	} {
		t.Run(engine.name, func(t *testing.T) {
			if got := engine.run(t, sevReportFieldsProgram, 30*time.Second); got != want {
				t.Fatalf("stdout %q, want %q", got, want)
			}
		})
	}
}

func TestSevReportSignatureRejectsInvalidKey(t *testing.T) {
	root := t.TempDir()
	source := `import sev from std/tee/sev

fn main() -> Void! {
    let mut raw = ByteBuffer.tryNew(sev.reportSize).expect("report buffer")
    raw.set(0x00, 5)
    raw.set(0x0A, 2)
    raw.set(0x34, 1)
    raw.set(0x38, 1)
    raw.set(sev.reportSignatureOffset, 1)
    raw.set(sev.reportSignatureOffset + 72, 1)
    let report = sev.reportWithKeyForTest(sev.parseReport(raw.freeze())?, 8)
    match sev.verifyReportSignature(&report, Bytes.zeros(0)) {
        Ok(_) -> print "accepted"
        Err(error) -> print error.message()
    }
}
`
	if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	reportPath, err := filepath.Abs("../../../std/tee/sev/report.kg")
	if err != nil {
		t.Fatal(err)
	}
	reportSource, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	reportSource = append(reportSource, []byte(`
pub pure fn reportWithKeyForTest(report: Report, key: u32) -> Report {
    Report { keyInfo: KeyInfo { raw: key }, ..report }
}
`)...)
	load := func(t *testing.T) *driver.Module {
		t.Helper()
		m, err := driver.LoadModule(root, driver.LoadOptions{
			Compiler: testCompiler(), StdRoot: "../../../std", Entry: "main.kg",
			Overlay: map[string][]byte{reportPath: reportSource},
		})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	want := "snp: forged or inconsistent signing key selection\n"
	t.Run("vm", func(t *testing.T) {
		var out, stderr bytes.Buffer
		code, err := driver.RunWith(load(t), driver.RunOptions{Cwd: root}, &out, &stderr, []string{"main.kg"})
		if err != nil || code != 0 || out.String() != want {
			t.Fatalf("vm: exit %d, error %v, stdout %q, stderr %s", code, err, out.String(), stderr.String())
		}
	})
	t.Run("native", func(t *testing.T) {
		if testCompiler().CCompiler() == nil {
			t.Skip("needs a C compiler")
		}
		exe := filepath.Join(t.TempDir(), "report-key")
		var stderr bytes.Buffer
		if ok, err := testBuild(load(t), exe, &stderr); err != nil || !ok {
			t.Fatalf("build: %v\n%s", err, stderr.String())
		}
		out, err := exec.Command(exe).CombinedOutput()
		if err != nil || string(out) != want {
			t.Fatalf("native: error %v, stdout %q", err, out)
		}
	})
}
