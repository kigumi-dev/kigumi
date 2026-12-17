package llgen_test

import (
	"regexp"
	"strings"
	"testing"
)

// volatileReadAt/volatileWriteAt take a bare address, so the MMIO register may
// sit at any byte offset: the access must not claim the value's natural
// alignment.
func TestVolatileAtClaimsNoAlignment(t *testing.T) {
	t.Parallel()
	ir := emitIR(t, `
import mem from std/mem

noalloc fn readStatus(addr: usize) -> u64 {
    unsafe { mem.volatileReadAt[u64](addr) }
}

noalloc fn writeStatus(addr: usize, value: u64) {
    unsafe { mem.volatileWriteAt[u64](addr, value) }
}

fn main() -> Void! {
    let addr: usize = 0x40021004
    unsafe { writeStatus(addr, readStatus(addr)) }
    print "${readStatus(addr)}"
}
`)
	read := fnBody(t, ir, "main.readStatus")
	if !regexp.MustCompile(`load volatile i64, ptr %\S+, align 1\n`).MatchString(read) {
		t.Errorf("volatileReadAt does not load with align 1:\n%s", read)
	}
	write := fnBody(t, ir, "main.writeStatus")
	if !regexp.MustCompile(`store volatile i64 %\S+, ptr %\S+, align 1\n`).MatchString(write) {
		t.Errorf("volatileWriteAt does not store with align 1:\n%s", write)
	}
	for _, body := range []string{read, write} {
		if strings.Contains(body, "align 8") {
			t.Errorf("a volatile-at access claims natural alignment:\n%s", body)
		}
	}
}
