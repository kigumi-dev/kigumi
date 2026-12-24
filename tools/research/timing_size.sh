#!/bin/sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
SCRIPT_DIR="$ROOT/tools/research"
OUT_DIR=${RESEARCH_OUT:-/home/hayao/Git/kigumi/docs-new/research}
KIGUMI=${KIGUMI_BIN:-/home/hayao/.claude/jobs/16ecda4d/tmp/bin/kigumi-17f822e2}
REV=$(git -C "$ROOT" rev-parse --short=8 HEAD)
OUT_MD="$OUT_DIR/timing_size_${REV}.md"
SCHEMA_JSON="$OUT_DIR/std_contracts_${REV}.json"

case "${GOMAXPROCS:-4}" in
  1 | 2 | 3 | 4) ;;
  *) GOMAXPROCS=4 ;;
esac
export GOMAXPROCS

free -g | head -2 >&2 || true
mkdir -p "$OUT_DIR"
TMP=$(mktemp -d "${TMPDIR:-/tmp}/timing_size.XXXXXX")
trap 'rm -rf "$TMP"' EXIT
mkdir -p "$TMP/stdprobe"

cat >"$TMP/stdprobe/mod.kg" <<'EOF'
Module { name: "std_probe" }

Toolchain {
    kigumi: Kigumi { version: ">=0.1" }
}
EOF
python3 -I - "$ROOT/std/catalog/catalog.json" "$TMP/stdprobe/main.kg" <<'PY'
import json
import sys

catalog, out = sys.argv[1], sys.argv[2]
with open(catalog) as f:
    data = json.load(f)
paths = [
    p["path"]
    for p in data["packages"]
    if p.get("visibility") == "public"
    and p["path"].startswith("std/")
    and p["path"] != "std/prelude"
]
lines = [f"import p{i} from {p}" for i, p in enumerate(paths)]
lines += ["", "fn main() {}"]
with open(out, "w") as f:
    f.write("\n".join(lines) + "\n")
PY

CHECK_TIME=$(python3 -I - "$KIGUMI" "$ROOT/std" "$TMP/stdprobe" "$TMP/check.out" <<'PY'
import subprocess
import sys
import time

kigumi, std, target, out = sys.argv[1:5]
start = time.monotonic()
proc = subprocess.run(
    [kigumi, "--std", std, "--offline", "--color", "never", "check", "--format", "json", target],
    capture_output=True,
    text=True,
)
elapsed = time.monotonic() - start
with open(out, "w") as f:
    f.write(proc.stdout)
print(f"{elapsed:.3f}")
if proc.returncode not in (0, 1):
    sys.stderr.write(proc.stderr)
    sys.exit(1)
PY
)

(cd "$ROOT" && go build -o "$TMP/schema_std" ./tools/research/schema_std)
"$TMP/schema_std" --std "$ROOT/std" --offline --out "$SCHEMA_JSON" "$TMP/stdprobe"

python3 -I - "$CHECK_TIME" "$SCHEMA_JSON" "$OUT_MD" "$REV" <<'PY'
import json
import os
import sys

check_time, schema_path, out_md, rev = sys.argv[1:5]
with open(schema_path) as f:
    doc = json.load(f)
kept_bytes = os.path.getsize(schema_path)
stripped = json.loads(json.dumps(doc))
for decl in stripped.get("declarations", []):
    contracts = decl.get("contracts")
    if isinstance(contracts, dict):
        contracts.pop("operations", None)
        contracts.pop("unresolved", None)
stripped_bytes = len(json.dumps(stripped, indent=2).encode()) + 1
decls = len(doc.get("declarations", []))
with_ops = sum(
    1
    for d in doc.get("declarations", [])
    if isinstance(d.get("contracts"), dict) and d["contracts"].get("operations")
)
lines = [
    f"# Timing and contract JSON size (17f822e2, {rev})",
    "",
    "One `kigumi check` run on the std probe module (imports every public std package).",
    "Contract JSON is the Schema IR document for all std packages (`kigumi emit-schema` layout).",
    "",
    "| metric | value |",
    "|---|---:|",
    f"| `check` wall time on std (s) | {check_time} |",
    f"| std contract JSON size (bytes) | {kept_bytes} |",
    f"| std contract JSON size, operations/unresolved stripped (bytes) | {stripped_bytes} |",
    f"| declarations in contract JSON | {decls} |",
    f"| declarations with operations | {with_ops} |",
    "",
]
with open(out_md, "w") as f:
    f.write("\n".join(lines))
print(f"check wall time: {check_time}s")
print(f"contract JSON: {kept_bytes} bytes (stripped {stripped_bytes} bytes, {decls} declarations)")
print(f"wrote {out_md}")
PY
