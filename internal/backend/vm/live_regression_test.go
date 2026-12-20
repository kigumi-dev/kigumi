package vm_test

import "testing"

// array.generate's fresh index objects must be released after each lent
// callback, including indices at or above the interning range.
func TestGenerateFixedReleasesFreshIndices(t *testing.T) {
	quiesce()
	src := `import array from std/array

fn main() {
    let xs = array.generate[Int, 2000]((i: usize) => 1)
    print "${xs.len()}"
}
`
	out, live, freedUses, strays := runTracked(t, src)
	if out != "2000\n" {
		t.Fatalf("stdout = %q, want 2000", out)
	}
	if freedUses != 0 || strays != 0 {
		t.Errorf("%d releases through a freed object, %d strays", freedUses, strays)
	}
	if live != 0 {
		t.Errorf("%d objects live after generate returned", live)
	}
}
