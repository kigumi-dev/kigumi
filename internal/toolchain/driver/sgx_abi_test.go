package driver_test

import (
	"testing"
	"time"
)

const sgxABIProgram = `import abi from std/tee/sgx/abi
import sgx from std/tee/sgx

print "${sgx.reportSize} ${abi.sizeReport} ${abi.reportKeyId} ${abi.reportMac}"
print "${abi.sizeReportData} ${abi.reportData} ${abi.sizeTargetInfo} ${abi.sizeKeyRequest}"
print "${abi.leafEreport} ${abi.leafEgetkey} ${abi.leafEexit} ${abi.leafEacceptcopy}"
print "${abi.pageTcs | abi.secinfoR | abi.secinfoW} ${abi.attrDebug | abi.attrMode64}"
print "${abi.tcsAep} ${abi.tcsOfsBasgx} ${abi.tcsOgsBasgx} ${abi.tcsGsLimit}"
print "${abi.sizeSecs} ${abi.sizeTcs} ${abi.sizeSecInfo} ${abi.sizeSigstruct}"
`

const sgxABIOutput = "384 432 384 416\n64 320 512 512\n0 1 4 7\n259 6\n40 48 56 68\n4096 4096 64 1808\n"

func TestSgxABILayoutVM(t *testing.T) {
	if got := runGeneratedVM(t, sgxABIProgram, 30*time.Second); got != sgxABIOutput {
		t.Fatalf("stdout %q, want %q", got, sgxABIOutput)
	}
}

func TestSgxABILayoutNative(t *testing.T) {
	if got := runGeneratedAOT(t, sgxABIProgram, 10*time.Second); got != sgxABIOutput {
		t.Fatalf("stdout %q, want %q", got, sgxABIOutput)
	}
}
