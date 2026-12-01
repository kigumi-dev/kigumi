package driver_test

import (
	"testing"
	"time"
)

// gzipMembersSrc repeats a cycle of members in one stream: a fixed-Huffman
// member, one with FEXTRA and FNAME, an empty member, and one with FHCRC.
// Every member after the first used to be decoded from a freshly sliced
// remainder; the decoder now walks one input buffer by absolute offset, so a
// member that is not first still finds its own optional header fields.
const gzipMembersSrc = `import gzip from std/compress/gzip
import hex from std/encoding/hex

fn append(mut dst: &mut Array[u8], src: Bytes) {
    let mut i: usize = 0
    for i < src.len() {
        dst.push(src[i])
        i = i + 1
    }
}

fn main() {
    let alpha = gzip.encode("alpha".toBytes())
    let empty = gzip.encode(Bytes.zeros(0))
    let named = hex.decode("1f8b081c0000000000ff02006162782e74787400686900cb4bcc4d4d512848acccc94f4c010095a3a1c30d000000").unwrap()
    let hcrc = hex.decode("1f8b08020000000000ff90c9cb4bcc4d4d512848acccc94f4c010095a3a1c30d000000").unwrap()
    let mut data = Array.empty[u8]()
    let mut want = Array.empty[u8]()
    let cycles: usize = 200
    let mut c: usize = 0
    for c < cycles {
        append(&mut data, alpha)
        append(&mut want, "alpha".toBytes())
        append(&mut data, named)
        append(&mut want, "named payload".toBytes())
        append(&mut data, empty)
        append(&mut data, hcrc)
        append(&mut want, "named payload".toBytes())
        c = c + 1
    }
    match gzip.decode(Bytes.fromArray(&data)) {
        Ok(b) -> print "ok=${b.equals(&Bytes.fromArray(&want))} members=${cycles * 4} bytes=${b.len()}"
        Err(e) -> print "err ${e.message()}"
    }
}
`

func TestRunGzipManyMembers(t *testing.T) {
	got := runGeneratedVM(t, gzipMembersSrc, 2*time.Minute)
	if want := "ok=true members=800 bytes=6200\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
