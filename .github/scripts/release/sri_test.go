package main

import (
	"strings"
	"testing"
)

func TestSRIFormatAndParse(t *testing.T) {
	const emptySHA1 = "sha1-2jmj7l5rSw0yVb/vlWAYkK/YBwk="
	const emptySHA256 = "sha256-47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="
	for value, algorithm := range map[string]string{emptySHA1: SHA1, emptySHA256: SHA256} {
		gotAlgorithm, sum, err := Parse(value)
		if err != nil || gotAlgorithm != algorithm || len(sum) == 0 {
			t.Fatalf("Parse(%q) = %q, %d bytes, %v", value, gotAlgorithm, len(sum), err)
		}
		if !Valid(value) {
			t.Fatalf("Valid(%q) = false", value)
		}
		formatted, err := Format(gotAlgorithm, sum)
		if err != nil || formatted != value {
			t.Fatalf("Format(%q) = %q, %v", value, formatted, err)
		}
	}
	for _, bad := range []string{
		"sha1-2jmj7l5rSw0yVb/vlWAYkK/YBwk",
		"sha1-2jmj7l5rSw0yVb_vlWAYkK_YBwk=",
		"sha1-2jmj7l5rSw0yVb/vlWAYkK/YBwk=\n",
		"sha256-2jmj7l5rSw0yVb/vlWAYkK/YBwk=",
		"sha512-47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=",
		"2jmj7l5rSw0yVb/vlWAYkK/YBwk=",
	} {
		if _, _, err := Parse(bad); err == nil {
			t.Fatalf("accepted invalid SRI %q", bad)
		}
		if Valid(bad) {
			t.Fatalf("Valid accepted invalid SRI %q", bad)
		}
	}
}

func TestSRISHA256Helpers(t *testing.T) {
	const empty = "sha256-47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="
	if got := SHA256Digest(nil); got != empty || !ValidSHA256(got) {
		t.Fatalf("SHA256Digest(nil) = %q", got)
	}
	if got, err := sha256SRIFromHex("e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"); err != nil || got != empty {
		t.Fatalf("sha256SRIFromHex = %q, %v", got, err)
	}
	if got, err := ParseSHA256(empty); err != nil || len(got) != 32 {
		t.Fatalf("ParseSHA256 = %d bytes, %v", len(got), err)
	}
	if ValidSHA256("sha1-2jmj7l5rSw0yVb/vlWAYkK/YBwk=") {
		t.Fatal("sha1 accepted as sha256")
	}
}

func TestSRICommitHelpers(t *testing.T) {
	sri, err := CommitFromHex(testCommit)
	if err != nil || !ValidCommit(sri) {
		t.Fatalf("CommitFromHex = %q, %v", sri, err)
	}
	hexValue, err := CommitHex(sri)
	if err != nil || hexValue != testCommit {
		t.Fatalf("CommitHex = %q, %v", hexValue, err)
	}
	sha256Hex := strings.Repeat("ab", 32)
	sha256SRI, err := CommitFromHex(sha256Hex)
	if err != nil || !strings.HasPrefix(sha256SRI, "sha256-") || !ValidCommit(sha256SRI) {
		t.Fatalf("sha256 CommitFromHex = %q, %v", sha256SRI, err)
	}
	if back, err := CommitHex(sha256SRI); err != nil || back != sha256Hex {
		t.Fatalf("sha256 CommitHex = %q, %v", back, err)
	}
	for _, bad := range []string{
		testCommit[:12],
		strings.ToUpper(testCommit),
		strings.Repeat("0", 39),
		strings.Repeat("0", 41),
		"sha1-2jmj7l5rSw0yVb/vlWAYkK/YBwk",
	} {
		if _, err := CommitFromHex(bad); err == nil {
			t.Fatalf("CommitFromHex accepted %q", bad)
		}
		if ValidCommit(bad) {
			t.Fatalf("ValidCommit accepted %q", bad)
		}
	}
}
