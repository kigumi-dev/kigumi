package main

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	SHA1   = "sha1"
	SHA256 = "sha256"
)

// Format returns `<algorithm>-<standard base64>` with padding. The digest
// length must match the algorithm.
func Format(algorithm string, sum []byte) (string, error) {
	size, ok := algorithmSize(algorithm)
	if !ok {
		return "", fmt.Errorf("unknown SRI algorithm %q", algorithm)
	}
	if len(sum) != size {
		return "", fmt.Errorf("SRI %s digest is %d bytes, got %d", algorithm, size, len(sum))
	}
	return algorithm + "-" + base64.StdEncoding.EncodeToString(sum), nil
}

// Parse validates an SRI value and returns its algorithm and digest bytes.
// Only standard base64 with required padding and canonical encoding is accepted.
func Parse(value string) (algorithm string, sum []byte, err error) {
	algorithm, text, ok := strings.Cut(value, "-")
	if !ok {
		return "", nil, fmt.Errorf("SRI %q needs `<algorithm>-<base64>`", value)
	}
	size, ok := algorithmSize(algorithm)
	if !ok {
		return "", nil, fmt.Errorf("unknown SRI algorithm %q", algorithm)
	}
	raw, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return "", nil, fmt.Errorf("SRI %q has invalid standard base64: %w", value, err)
	}
	if len(raw) != size {
		return "", nil, fmt.Errorf("SRI %s digest is %d bytes, got %d", algorithm, size, len(raw))
	}
	if base64.StdEncoding.EncodeToString(raw) != text {
		return "", nil, fmt.Errorf("SRI %q is not canonical padded standard base64", value)
	}
	return algorithm, raw, nil
}

func algorithmSize(algorithm string) (int, bool) {
	switch algorithm {
	case SHA1:
		return sha1.Size, true
	case SHA256:
		return sha256.Size, true
	default:
		return 0, false
	}
}

// Valid reports whether value is a canonical SRI digest.
func Valid(value string) bool {
	_, _, err := Parse(value)
	return err == nil
}

// ValidSHA256 reports whether value is a canonical sha256 SRI digest.
func ValidSHA256(value string) bool {
	algorithm, _, err := Parse(value)
	return err == nil && algorithm == SHA256
}

// ParseSHA256 returns the digest bytes of a canonical sha256 SRI value.
func ParseSHA256(value string) ([]byte, error) {
	algorithm, sum, err := Parse(value)
	if err != nil {
		return nil, err
	}
	if algorithm != SHA256 {
		return nil, fmt.Errorf("SRI algorithm is %s, want %s", algorithm, SHA256)
	}
	return sum, nil
}

// ValidCommit reports whether value is a full Git commit object ID in SRI.
func ValidCommit(value string) bool {
	algorithm, sum, err := Parse(value)
	if err != nil {
		return false
	}
	return (algorithm == SHA1 && len(sum) == sha1.Size) || (algorithm == SHA256 && len(sum) == sha256.Size)
}

// CommitFromHex formats a full lowercase hex commit object ID as SRI,
// choosing the algorithm from its width.
func CommitFromHex(value string) (string, error) {
	algorithm := ""
	switch len(value) {
	case sha1.Size * 2:
		algorithm = SHA1
	case sha256.Size * 2:
		algorithm = SHA256
	default:
		return "", fmt.Errorf("commit id is %d hex digits; want 40 (sha1) or 64 (sha256)", len(value))
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return "", fmt.Errorf("commit id must be lowercase hex")
		}
	}
	sum, err := hex.DecodeString(value)
	if err != nil {
		return "", err
	}
	return Format(algorithm, sum)
}

// CommitHex validates an SRI commit and returns the lowercase hex used by Git.
func CommitHex(value string) (string, error) {
	algorithm, sum, err := Parse(value)
	if err != nil {
		return "", err
	}
	if algorithm != SHA1 && algorithm != SHA256 {
		return "", fmt.Errorf("commit SRI algorithm must be sha1 or sha256, got %s", algorithm)
	}
	if len(sum) != sha1.Size && len(sum) != sha256.Size {
		return "", fmt.Errorf("commit SRI digest has %d bytes", len(sum))
	}
	return hex.EncodeToString(sum), nil
}

// SHA256Digest returns the sha256 SRI value of data.
func SHA256Digest(data []byte) string {
	sum := sha256.Sum256(data)
	out, _ := Format(SHA256, sum[:])
	return out
}

func sha256SRIFromHex(value string) (string, error) {
	if len(value) != sha256.Size*2 {
		return "", fmt.Errorf("sha256 digest is %d hex digits; want 64", len(value))
	}
	sum, err := hex.DecodeString(value)
	if err != nil {
		return "", fmt.Errorf("sha256 digest is not hex: %w", err)
	}
	return Format(SHA256, sum)
}

func canonicalCommitSRI(value string) (string, error) {
	if ValidCommit(value) {
		return value, nil
	}
	out, err := CommitFromHex(value)
	if err != nil {
		return "", fmt.Errorf("commit %q is not a full git object id: %w", value, err)
	}
	return out, nil
}
