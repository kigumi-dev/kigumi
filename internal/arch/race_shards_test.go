package arch_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestRaceShardsIncludeMIRChildPackages(t *testing.T) {
	root := "../.."
	data, err := os.ReadFile(root + "/.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`shard_tests\.sh[^\n]+ (kigumi/internal/\$\{\{ matrix\.pkg \}\}[^ ]*) all\)`)
	match := pattern.FindStringSubmatch(string(data))
	if len(match) != 2 {
		t.Fatal("cannot identify the race matrix's test enumeration")
	}
	pkg := strings.ReplaceAll(match[1], "${{ matrix.pkg }}", "compiler/mir")
	existing := testNames(t, root, "kigumi/internal/compiler/mir/...")
	counts := map[string]int{}
	for shard := range 4 {
		for _, name := range shardSelection(t, root, shard, pkg) {
			counts[name]++
		}
	}
	var missing []string
	for name := range existing {
		if counts[name] != 1 {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("%d MIR tests are not selected exactly once; examples: %v", len(missing), missing[:min(5, len(missing))])
	}
}
