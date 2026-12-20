package sri

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestRoundTripCommitAndDigest(t *testing.T) {
	sha1Hex := strings.Repeat("0123456789abcdef", 2) + "01234567"
	got, err := CommitFromHex(sha1Hex)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "sha1-") || !strings.HasSuffix(got, "=") {
		t.Fatalf("commit SRI = %q", got)
	}
	hexOut, err := CommitHex(got)
	if err != nil || hexOut != sha1Hex {
		t.Fatalf("CommitHex = %q, %v", hexOut, err)
	}
	raw := make([]byte, 32)
	sum := SHA256Digest(raw)
	if !ValidSHA256(sum) {
		t.Fatalf("SHA256Digest = %q", sum)
	}
	if raw, err := ParseSHA256(sum); err != nil || len(raw) != 32 {
		t.Fatalf("ParseSHA256 = %d, %v", len(raw), err)
	}
}

func TestRejectsNonCanonicalAndOldForms(t *testing.T) {
	raw := strings.Repeat("a", 32)
	good := "sha256-" + base64.StdEncoding.EncodeToString([]byte(raw))
	for _, bad := range []string{
		"sha256:" + strings.Repeat("00", 32),
		"h1:" + strings.Repeat("0", 64),
		strings.TrimSuffix(good, "="),
		"sha256-" + strings.ReplaceAll(strings.TrimPrefix(good, "sha256-"), "+", "-"),
		"md5-" + base64.StdEncoding.EncodeToString([]byte("1234567890123456")),
	} {
		if bad == good {
			continue
		}
		if Valid(bad) {
			t.Errorf("accepted non-canonical SRI %q", bad)
		}
	}
	if key := CacheKey(good); strings.ContainsAny(key, "/+=") || key == "" {
		t.Fatalf("CacheKey = %q", key)
	}
}
