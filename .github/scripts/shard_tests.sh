#!/usr/bin/env bash
# Print a `go test -run` expression for one shard of a package's top-level tests.
#
# usage: shard_tests.sh <index> <count> <package> [all|vm|aot]
#
# Corpus tests split their fixtures through KIGUMI_TEST_SHARD inside the test binary, so every
# shard runs them. Checks that count the whole corpus run only in shard 0. Every other test is
# assigned to exactly one shard by a hash of its name, which spreads the hundreds of small
# native builds that would otherwise serialize on one runner.
#
# The mode picks which corpus tests every shard runs: `all` (default) runs every corpus test,
# `vm` the ones the VM or the IR backend can run, and `aot` the native-build ones. The hermetic
# job uses `vm` and the AOT matrix uses `aot`, so neither job repeats the other's corpus work.
set -euo pipefail

index=${1:?shard index}
count=${2:?shard count}
pkg=${3:?package}
mode=${4:-all}

# fixture_tests must be exactly the tests that reach fixture.Shards; internal/arch derives that set
# from the test sources and fails when this list drifts from it. aot_tests are the ones that need a
# C toolchain; vm_tests run without one (the VM, the IR backend and native emission), so the
# hermetic job keeps them and the AOT matrix does not repeat them.
aot_tests='TestAotCorpus'
vm_tests='TestArrayAcceleratorsMatchKigumiBodies
TestConstFixturesEmitNatively
TestCorpusOwnershipBeforeVerifier
TestIRDump
TestLazyStdBuildMatchesEager
TestLazyStdCheckMatchesEager
TestMutatedMIR
TestRunCorpusEngines
TestRunCorpusVMCoverage
TestSemDriverFixtures
TestStaticFixturesEmitNatively
TestStdUnitMatchesOwnStdOnTheSweep
TestTextAcceleratorsMatchKigumiBodies
TestUnitSweepSemFixtures'
fixture_tests=$aot_tests$'\n'$vm_tests
all_whole_tests='TestRCCallCounts
TestManifestFresh'
whole_tests=$all_whole_tests

case $mode in
  all) ;;
  vm)
    fixture_tests=$vm_tests
    ;;
  aot)
    fixture_tests=$aot_tests
    whole_tests=''
    ;;
  *)
    echo "shard_tests: unknown mode '$mode' (want all, vm or aot)" >&2
    exit 2
    ;;
esac

[[ $index =~ ^[0-9]+$ ]] || { echo "shard_tests: shard index '$index' is not a non-negative integer" >&2; exit 2; }
[[ $count =~ ^[0-9]+$ ]] || { echo "shard_tests: shard count '$count' is not a positive integer" >&2; exit 2; }
index=$((10#$index))
count=$((10#$count))
((count > 0)) || { echo "shard_tests: shard count must be positive, got $count" >&2; exit 2; }
((index < count)) || { echo "shard_tests: shard index $index is not below the count $count" >&2; exit 2; }

list=$(go test -list '^Test' "$pkg")
[ -n "$list" ] || { echo "shard_tests: go test -list returned nothing for $pkg" >&2; exit 1; }

SHARD_LIST=$list python3 - "$index" "$count" "$fixture_tests" "$whole_tests" "$all_whole_tests" "$aot_tests" "$vm_tests" <<'PY'
import hashlib, os, sys
index = int(sys.argv[1])
count = int(sys.argv[2])
fixture_tests, whole_tests, all_whole_tests, aot_tests, vm_tests = sys.argv[3:8]
skip = set(aot_tests.splitlines()) | set(vm_tests.splitlines()) | set(all_whole_tests.splitlines())
regex = fixture_tests.splitlines()
if index == 0 and whole_tests:
    regex.extend(whole_tests.splitlines())
for test in os.environ["SHARD_LIST"].splitlines():
    if not test.startswith("Test") or test in skip:
        continue
    digest = hashlib.sha256(test.encode()).hexdigest()[:7]
    if int(digest, 16) % count == index:
        regex.append(test)
sys.stdout.write("^(" + "|".join(regex) + ")$\n")
PY
