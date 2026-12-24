#!/bin/sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
PROBES="$ROOT/tools/research/probes"
KIGUMI=${KIGUMI_BIN:-/home/hayao/.claude/jobs/16ecda4d/tmp/bin/kigumi-17f822e2}
EXPECTED="$PROBES/expected_today.txt"
UPDATE=0
if [ "${1:-}" = "--update" ]; then
  UPDATE=1
fi

case "${GOMAXPROCS:-4}" in
  1 | 2 | 3 | 4) ;;
  *) GOMAXPROCS=4 ;;
esac
export GOMAXPROCS

TMP=$(mktemp -d "${TMPDIR:-/tmp}/run_probes.XXXXXX")
trap 'rm -rf "$TMP"' EXIT
OUT="$TMP/current.txt"

for probe in p1 p2 p3 p4 p5 p6 p7; do
  dir="$PROBES/$probe"
  case "$probe" in
    p1) fns="dropWeak dropShared" ;;
    p2) fns="consume useLoud useInt" ;;
    p3) fns="body makeOnly makeAndDrop" ;;
    p4) fns="applyTo usePure useLoud" ;;
    p5) fns="applyTo tick" ;;
    p6) fns="fresh listed grow measure" ;;
    p7) fns="fresh consume" ;;
  esac
  {
    echo "=== $probe check ==="
    cd "$dir"
    rc=0
    "$KIGUMI" --std "$ROOT/std" --offline --color never --pretty never check . 2>&1 || rc=$?
    echo "exit: $rc"
    for fn in $fns; do
      echo "=== $probe explain $probe.$fn ==="
      rc=0
      "$KIGUMI" --std "$ROOT/std" --offline --color never --pretty never explain --fn "$probe.$fn" . 2>&1 || rc=$?
      echo "exit: $rc"
    done
  } >>"$OUT"
  cd "$ROOT"
done

if [ "$UPDATE" = 1 ]; then
  cp "$OUT" "$EXPECTED"
  echo "updated $EXPECTED" >&2
  exit 0
fi

if diff -u "$EXPECTED" "$OUT"; then
  echo "probes match $EXPECTED" >&2
else
  echo "probe output differs from $EXPECTED (rerun with --update to record)" >&2
  exit 1
fi
