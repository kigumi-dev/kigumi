package driver_test

import (
	"testing"
	"time"
)

func TestASCIIHexEscapesVMAndNative(t *testing.T) {
	const src = `let s = "\x00\x1b\x7F\x41"
print "${s.len()}:${s[0]}:${s[1]}:${s[2]}:${s[3]}"
print "${'\x41'}:${'\x7d'}"
let b = b"\x80\xff"
print "${b[0]}:${b[1]}"
print "\x24{literal}"
`
	const want = "4:0:27:127:65\nA:}\n128:255\n${literal}\n"
	t.Run("VM", func(t *testing.T) {
		if got := runGeneratedVM(t, src, time.Minute); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
	t.Run("native", func(t *testing.T) {
		if got := runGeneratedAOT(t, src, time.Minute); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}
