//go:build unix

package bench

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const shardPkg = "kigumi/fake"

var shardFakeList = []string{
	"TestAotCorpus",
	"TestArrayAcceleratorsMatchKigumiBodies",
	"TestRCCallCounts",
	"TestManifestFresh",
	"TestAlpha",
	"TestBeta",
	"TestGamma",
	"TestDelta",
	"TestEpsilon",
	"TestZeta",
	"TestEta",
	"TestTheta",
	"TestIota",
	"TestKappa",
	"ok\tkigumi/fake",
}

func shardReference(index, count int, mode string, list []string) string {
	aot := []string{"TestAotCorpus"}
	vm := []string{
		"TestArrayAcceleratorsMatchKigumiBodies",
		"TestConstFixturesEmitNatively",
		"TestCorpusOwnershipBeforeVerifier",
		"TestIRDump",
		"TestLazyStdBuildMatchesEager",
		"TestLazyStdCheckMatchesEager",
		"TestMutatedMIR",
		"TestRunCorpusEngines",
		"TestRunCorpusVMCoverage",
		"TestSemDriverFixtures",
		"TestStaticFixturesEmitNatively",
		"TestStdUnitMatchesOwnStdOnTheSweep",
		"TestTextAcceleratorsMatchKigumiBodies",
		"TestUnitSweepSemFixtures",
	}
	allWhole := []string{"TestRCCallCounts", "TestManifestFresh"}
	var fixture, whole []string
	switch mode {
	case "all":
		fixture = append(append([]string{}, aot...), vm...)
		whole = allWhole
	case "vm":
		fixture = vm
		whole = allWhole
	case "aot":
		fixture = aot
	}
	skip := map[string]bool{}
	for _, s := range [][]string{aot, vm, allWhole} {
		for _, name := range s {
			skip[name] = true
		}
	}
	regex := append([]string{}, fixture...)
	if index == 0 {
		regex = append(regex, whole...)
	}
	for _, line := range list {
		if !strings.HasPrefix(line, "Test") || skip[line] {
			continue
		}
		sum := sha256.Sum256([]byte(line))
		v, err := strconv.ParseUint(hex.EncodeToString(sum[:])[:7], 16, 32)
		if err != nil {
			panic(err)
		}
		if int(v)%count == index {
			regex = append(regex, line)
		}
	}
	return "^(" + strings.Join(regex, "|") + ")$\n"
}

func shardScriptEnv(t *testing.T) (root, logPath string) {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	logPath = filepath.Join(t.TempDir(), "log")
	var quoted []string
	for _, line := range shardFakeList {
		quoted = append(quoted, "'"+line+"'")
	}
	fakeGo := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$SHARD_TEST_LOG\"\nprintf '%s\\n' " + strings.Join(quoted, " ") + "\n"
	if err := os.WriteFile(filepath.Join(binDir, "go"), []byte(fakeGo), 0o755); err != nil {
		t.Fatal(err)
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(py, filepath.Join(binDir, "python3")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	t.Setenv("SHARD_TEST_LOG", logPath)
	return root, logPath
}

func runShardScript(t *testing.T, root string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("/bin/bash", append([]string{".github/scripts/shard_tests.sh"}, args...)...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestShardScriptRejectsInvalidSelectors(t *testing.T) {
	root, logPath := shardScriptEnv(t)
	for _, args := range [][]string{
		{"8", "4", shardPkg},
		{"-1", "4", shardPkg},
		{"x", "4", shardPkg},
		{"0", "0", shardPkg},
		{"0", "4", shardPkg, "bogus"},
	} {
		if out, err := runShardScript(t, root, args...); err == nil {
			t.Errorf("shard_tests.sh %v succeeded:\n%s", args, out)
		}
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		b, _ := os.ReadFile(logPath)
		t.Fatalf("invalid selectors invoked go:\n%s", b)
	}
}

func TestShardScriptMatchesReferenceSelection(t *testing.T) {
	root, _ := shardScriptEnv(t)
	for _, mode := range []string{"all", "vm", "aot"} {
		for _, count := range []int{1, 2, 4} {
			for index := 0; index < count; index++ {
				out, err := runShardScript(t, root, strconv.Itoa(index), strconv.Itoa(count), shardPkg, mode)
				if err != nil {
					t.Fatalf("shard_tests.sh %d %d %s %s: %v\n%s", index, count, shardPkg, mode, err, out)
				}
				want := shardReference(index, count, mode, shardFakeList)
				if out != want {
					t.Errorf("shard_tests.sh %d %d %s %s:\ngot  %q\nwant %q", index, count, shardPkg, mode, out, want)
				}
			}
		}
	}
}

func devTestScriptEnv(t *testing.T) (root, logPath string) {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	logPath = filepath.Join(t.TempDir(), "log")
	fakeGo := `#!/bin/sh
printf '%s\n' "$*" >> "$DEVTEST_LOG"
if [ "$1" = env ] && [ "$2" = GOVERSION ]; then
  printf '%s\n' 'go1.26.0'
  exit 0
fi
if [ "$1" = list ]; then
  if [ "${DEVTEST_LIST_FAIL:-0}" = 1 ]; then
    printf '%s\n' 'kigumi/internal/broken' 'kigumi/internal/ok'
    exit 1
  fi
  printf '%s\n' 'kigumi/internal/ok' 'kigumi/internal/toolchain/driver'
  exit 0
fi
exit 0
`
	if err := os.WriteFile(filepath.Join(binDir, "go"), []byte(fakeGo), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DEVTEST_LOG", logPath)
	t.Setenv("KIG_TEST_MIN_FREE_MIB", "0")
	return root, logPath
}

func runDevTest(t *testing.T, root string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("/bin/bash", append([]string{"scripts/dev-test.sh"}, args...)...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestDevTestQuickPropagatesGoListFailure(t *testing.T) {
	root, logPath := devTestScriptEnv(t)
	t.Setenv("DEVTEST_LIST_FAIL", "1")
	tmp := t.TempDir()
	out, err := runDevTest(t, root, "--tmpdir", tmp, "quick")
	if err == nil {
		t.Fatalf("dev-test.sh quick succeeded when go list failed:\n%s", out)
	}
	log, _ := os.ReadFile(logPath)
	if strings.Contains(string(log), "test ") {
		t.Fatalf("dev-test.sh ran go test after go list failed:\n%s", log)
	}
}

func TestDevTestQuickExcludesDriver(t *testing.T) {
	root, logPath := devTestScriptEnv(t)
	tmp := t.TempDir()
	out, err := runDevTest(t, root, "--tmpdir", tmp, "quick")
	if err != nil {
		t.Fatalf("dev-test.sh quick: %v\n%s", err, out)
	}
	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var tested string
	for _, line := range strings.Split(string(log), "\n") {
		if strings.HasPrefix(line, "test ") {
			tested = line
		}
	}
	if tested == "" {
		t.Fatalf("dev-test.sh did not run go test:\n%s", log)
	}
	if !strings.Contains(tested, "kigumi/internal/ok") || strings.Contains(tested, "toolchain/driver") {
		t.Fatalf("quick test invocation = %q, want internal/ok without driver", tested)
	}
}

func TestDevTestRejectsUnsupportedOrInvalidShard(t *testing.T) {
	root, logPath := devTestScriptEnv(t)
	for _, args := range [][]string{
		{"quick", "--shard", "nonsense"},
		{"--shard", "0/2", "quick"},
	} {
		tmp := t.TempDir()
		full := append([]string{"--tmpdir", tmp}, args...)
		out, err := runDevTest(t, root, full...)
		if err == nil {
			t.Errorf("dev-test.sh %v succeeded:\n%s", full, out)
		}
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		b, _ := os.ReadFile(logPath)
		t.Fatalf("invalid or unsupported shard ran go:\n%s", b)
	}
}
