#!/bin/sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
SCRIPT_DIR="$ROOT/tools/research"
EXP_ROOT=${EXP_ROOT:-/home/hayao/Git/exp}
OUT_DIR=${RESEARCH_OUT:-/home/hayao/Git/kigumi/docs-new/research}
REV=$(git -C "$ROOT" rev-parse --short=8 HEAD)
OUT=${1:-"$OUT_DIR/op_baseline_${REV}.json"}
BODILESS_OUT="$OUT_DIR/bodiless_std_${REV}.json"

case "${GOMAXPROCS:-4}" in
  1 | 2 | 3 | 4) ;;
  *) GOMAXPROCS=4 ;;
esac
export GOMAXPROCS

free -g | head -2 >&2 || true
mkdir -p "$OUT_DIR"
TMP=$(mktemp -d "${TMPDIR:-/tmp}/op_baseline.XXXXXX")
trap 'rm -rf "$TMP"' EXIT
mkdir -p "$TMP/out" "$TMP/stdprobe"

(cd "$ROOT" && go build -o "$TMP/opdump" ./tools/research/opdump)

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

dump() {
  target=$1
  out=$2
  causes=$3
  bodiless=${4:-}
  if [ -n "$bodiless" ]; then
    "$TMP/opdump" --std "$ROOT/std" --offline --out "$out" --causes-out "$causes" \
      --bodiless-out "$bodiless" "$target" 2>"$TMP/opdump.err" || {
      cat "$TMP/opdump.err" >&2
      exit 1
    }
  else
    "$TMP/opdump" --std "$ROOT/std" --offline --out "$out" --causes-out "$causes" \
      "$target" 2>"$TMP/opdump.err" || {
      cat "$TMP/opdump.err" >&2
      exit 1
    }
  fi
  if [ -s "$TMP/opdump.err" ]; then
    sed 's/^/opdump: /' "$TMP/opdump.err" >&2
  fi
}

dump "$TMP/stdprobe" "$TMP/out/std.json" "$TMP/out/std_causes.json" "$BODILESS_OUT"

for mf in "$EXP_ROOT"/*/mod.kg; do
  [ -f "$mf" ] || continue
  dir=$(dirname "$mf")
  name=$(basename "$dir")
  dump "$dir" "$TMP/out/exp_${name}.json" "$TMP/out/exp_${name}_causes.json"
done

for mf in "$ROOT"/examples/*/mod.kg; do
  [ -f "$mf" ] || continue
  dir=$(dirname "$mf")
  name=$(basename "$dir")
  dump "$dir" "$TMP/out/examples_${name}.json" "$TMP/out/examples_${name}_causes.json"
done
if [ -f "$ROOT/examples/data_tools/units/mod.kg" ]; then
  dump "$ROOT/examples/data_tools/units" \
    "$TMP/out/examples_data_tools__units.json" \
    "$TMP/out/examples_data_tools__units_causes.json"
fi

python3 -I - "$ROOT" "$EXP_ROOT" "$REV" "$TMP/out" "$TMP/baseline_nostats.json" <<'PY'
import datetime
import json
import os
import sys

root, exp_root, rev, outdir, outfile = sys.argv[1:6]


def read(path):
    with open(path) as f:
        return json.load(f)


def load_modules(prefix):
    out = {}
    causes = {}
    for name in sorted(os.listdir(outdir)):
        if not name.startswith(prefix) or not name.endswith(".json"):
            continue
        if name.endswith("_causes.json"):
            continue
        mod = name[len(prefix): -len(".json")]
        out[mod] = read(os.path.join(outdir, name))
        causes[mod] = read(os.path.join(outdir, f"{prefix}{mod}_causes.json"))
    return out, causes


std = read(os.path.join(outdir, "std.json"))
std_causes = read(os.path.join(outdir, "std_causes.json"))
exp, exp_causes = load_modules("exp_")
examples, examples_causes = load_modules("examples_")
data = {
    "meta": {
        "compiler": f"kigumi master {rev} (worktree {root}); opdump built from this tree and linking internal/compiler/sem + internal/cli/session; no explain patch",
        "std": "std/ of the same tree; every public std package from std/catalog/catalog.json (prelude implicit) imported by one probe module",
        "exp": f"{exp_root} modules with mod.kg (read-only): {', '.join(sorted(exp))}",
        "examples": "examples/*/mod.kg of the same tree plus examples/data_tools/units as data_tools__units",
        "keys": "pkg/path.Name for free functions, pkg/path.Owner.Name for methods and associated functions; duplicate overload keys get #<n> as in the audit baseline",
        "target": "host, hosted, default profiles; --offline",
        "produced": datetime.date.today().isoformat(),
    },
    "std": std,
    "exp": exp,
    "examples": examples,
    "causes": {
        "std": std_causes,
        "exp": exp_causes,
        "examples": examples_causes,
    },
}
with open(outfile, "w") as f:
    json.dump(data, f, indent=1, sort_keys=True)
    f.write("\n")
PY

python3 -I "$SCRIPT_DIR/op_stats.py" --json-stats "$TMP/baseline_nostats.json" >"$TMP/stats.json"

python3 -I - "$TMP/baseline_nostats.json" "$TMP/stats.json" "$OUT" <<'PY'
import json
import sys

with open(sys.argv[1]) as f:
    data = json.load(f)
with open(sys.argv[2]) as f:
    stats = json.load(f)
data["stats"] = stats
with open(sys.argv[3], "w") as f:
    json.dump(data, f, indent=1, sort_keys=True)
    f.write("\n")
PY

python3 -I - "$OUT" <<'PY'
import json
import sys

with open(sys.argv[1]) as f:
    data = json.load(f)
s = data["stats"]
for label, key in (("std", "std"), ("exp", "expOwnPackages"), ("examples", "examplesOwnPackages")):
    c = s[key]
    total = c["functions"]
    unk = c["anyUnknownFact"]
    rate = 0.0 if total == 0 else 100.0 * unk / total
    print(f"{label}: {total} functions, {unk} with an unknown fact ({rate:.1f}%)")
print(f"wrote {sys.argv[1]}")
PY
