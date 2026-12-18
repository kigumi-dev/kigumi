package driver_test

import (
	"testing"
	"time"
)

const textErrorProgram = `import error from std/error

fn missing() -> Void! {
    fail error.text("missing entry")
}

match missing() {
    Err(e) -> print e.message()
    Ok(_) -> print "unexpected success"
}
let wrapped = error.context(error.text("鍵がありません"), "open")
print wrapped.message()
match error.as[error.TextError](&wrapped) {
    Some(e) -> print e.message()
    None -> print "unexpected type"
}
match error.cause(wrapped) {
    Some(e) -> print e.message()
    None -> print "unexpected cause"
}
`

const textErrorOutput = "missing entry\nopen: 鍵がありません\n鍵がありません\n鍵がありません\n"

func TestTextErrorVM(t *testing.T) {
	if got := runGeneratedVM(t, textErrorProgram, 30*time.Second); got != textErrorOutput {
		t.Fatalf("stdout %q, want %q", got, textErrorOutput)
	}
}

func TestTextErrorNative(t *testing.T) {
	if got := runGeneratedAOT(t, textErrorProgram, 10*time.Second); got != textErrorOutput {
		t.Fatalf("stdout %q, want %q", got, textErrorOutput)
	}
}
