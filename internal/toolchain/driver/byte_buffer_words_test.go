package driver_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"kigumi/internal/toolchain/driver"
)

const byteBufferWordsProgram = `let mut b = ByteBuffer.tryNew(24).expect("buffer")
b.set(0, 170)
b.setU64At(1, 0x0807060504030201)
b.setU32At(10, 0xFEDCBA98)
b.setU16At(15, 0x1234)
b.setU64At(16, 0xFFFFFFFFFFFFFFFF)
print "${b.get(0).unwrap()} ${b.get(1).unwrap()} ${b.get(8).unwrap()} ${b.get(9).unwrap()}"
print "${b.getU64At(1)} ${b.getU32At(10)} ${b.getU16At(15)}"
print "${b.getU64At(16)} ${b.getU64(2)}"
`

const byteBufferWordsOutput = "170 1 8 0\n578437695752307201 4275878552 65332\n18446744073709551615 18446744073709551615\n"

func TestByteBufferWordsVM(t *testing.T) {
	if got := runGeneratedVM(t, byteBufferWordsProgram, 30*time.Second); got != byteBufferWordsOutput {
		t.Fatalf("stdout %q, want %q", got, byteBufferWordsOutput)
	}
}

func TestByteBufferWordsNative(t *testing.T) {
	if got := runGeneratedAOT(t, byteBufferWordsProgram, 10*time.Second); got != byteBufferWordsOutput {
		t.Fatalf("stdout %q, want %q", got, byteBufferWordsOutput)
	}
}

func TestByteBufferWordsBounds(t *testing.T) {
	for _, call := range []string{
		"b.getU16At(7)", "b.getU32At(5)", "b.getU64At(1)",
		"b.setU16At(7, 1)", "b.setU32At(5, 1)", "b.setU64At(1, 1)",
		"b.getU64At(last)", "b.setU64At(last, 1)",
	} {
		t.Run(call, func(t *testing.T) {
			m := generatedModule(t, "let mut b = ByteBuffer.tryNew(8).expect(\"buffer\")\nlet zero: usize = 0\nlet last = zero.wrappingSub(1)\n_ = "+call+"\n")
			var out, errOut bytes.Buffer
			code, err := driver.RunWith(m, driver.RunOptions{Cwd: t.TempDir()}, &out, &errOut, []string{"main/main.kg"})
			if err != nil || code == 0 || !strings.Contains(errOut.String(), "panic: ByteBuffer word out of range") {
				t.Fatalf("exit=%d err=%v stdout=%q stderr=%q", code, err, out.String(), errOut.String())
			}
		})
	}
}
