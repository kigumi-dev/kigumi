package driver_test

import (
	"regexp"
	"testing"
)

var entropySourceRows = []struct {
	triple string
	calls  []string
}{
	{"x86_64-linux-musl", []string{"getrandom"}},
	{"aarch64-macos", []string{"getentropy"}},
	{"aarch64-linux-android26", []string{"arc4random_buf"}},
	{"aarch64-ios15.0", []string{"arc4random_buf"}},
	{"x86_64-windows-gnu", []string{"BCryptGenRandom"}},
	{"wasm32-wasi", []string{"__wasi_random_get"}},
	{"x86_64-freebsd", []string{"getentropy", "arc4random_buf"}},
	{"x86_64-netbsd", []string{"getentropy", "arc4random_buf"}},
	{"x86_64-openbsd", []string{"getentropy", "arc4random_buf"}},
}

var entropyCallShapes = map[string]string{
	"BCryptGenRandom":   `declare i32 @BCryptGenRandom\(ptr, ptr, i32, i32\)`,
	"__wasi_random_get": `declare zeroext i16 @__wasi_random_get\(ptr, i32\)`,
}

func TestEntropySourceOnEachHostedOS(t *testing.T) {
	t.Parallel()
	const src = "fn main() -> Void! {\n    let b = host.entropy().bytes(300)?\n    print \"${b.len()}\"\n}\n"
	for _, row := range entropySourceRows {
		t.Run(row.triple, func(t *testing.T) {
			t.Parallel()
			ir := irFor(t, mustTarget(t, row.triple, ""), src)
			for _, name := range row.calls {
				if !regexp.MustCompile(`call [^@\n]*@` + name + `\(`).MatchString(ir) {
					t.Errorf("std/entropy on %s does not call %s", row.triple, name)
				}
				if shape, ok := entropyCallShapes[name]; ok && !regexp.MustCompile(shape).MatchString(ir) {
					t.Errorf("std/entropy on %s calls %s with an unexpected signature", row.triple, name)
				}
			}
		})
	}
}
