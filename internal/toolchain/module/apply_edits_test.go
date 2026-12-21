package module

import (
	"bytes"
	"testing"
)

func TestApplyEditsOnePassIsByteIdentical(t *testing.T) {
	src := []byte("0123456789abcdefghij")
	edits := []sourceEdit{
		{start: 15, end: 18, text: "XYZ"},
		{start: 2, end: 4, text: "AB"},
		{start: 10, end: 10, text: "!!"},
	}
	got := applyEdits(src, edits)
	want := []byte("01AB456789!!abcdeXYZij")
	if !bytes.Equal(got, want) {
		t.Fatalf("applyEdits = %q, want %q", got, want)
	}
	if string(src) != "0123456789abcdefghij" {
		t.Fatalf("applyEdits modified its input: %q", src)
	}
	if out := applyEdits(src, nil); !bytes.Equal(out, src) || &out[0] == &src[0] {
		t.Fatalf("no-edit result = %q, must be an unchanged copy", out)
	}
}
