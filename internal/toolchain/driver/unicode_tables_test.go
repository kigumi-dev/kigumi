package driver_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestUnicodeTablesArePinned guards the std/text tables; generator lives in tools/unicode.
func TestUnicodeTablesArePinned(t *testing.T) {
	t.Parallel()
	const ucd = "UCD 18.0.0"
	want := map[string]string{
		"unicode_tables.kg": "c7ebbc9d164a8603b81925f662b2e8ef011a7b701fcad2f804411efcd4f806c0",
		"unicode_lookup.kg": "0658eb3a808fde63db98d980201debcc4abf7500633be5622a2464141103ad3a",
	}
	for name, hash := range want {
		data, err := os.ReadFile(filepath.Join("../../../std/text", name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data[:min(len(data), 256)]), ucd) {
			t.Errorf("%s does not name %s", name, ucd)
		}
		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != hash {
			t.Errorf("%s content hash = %s, want %s; regenerate the tables instead of editing them", name, got, hash)
		}
	}
}
