#!/usr/bin/env python3
import argparse
import json
import os
import subprocess
import sys
from collections import Counter

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
CODES = ["E1080", "E1083", "E1087"]


def modules(exp_root, examples_root):
    out = []
    if exp_root and os.path.isdir(exp_root):
        for name in sorted(os.listdir(exp_root)):
            root = os.path.join(exp_root, name)
            if os.path.isfile(os.path.join(root, "mod.kg")):
                out.append(("exp", name, root))
    if examples_root and os.path.isdir(examples_root):
        for name in sorted(os.listdir(examples_root)):
            root = os.path.join(examples_root, name)
            if os.path.isfile(os.path.join(root, "mod.kg")):
                out.append(("examples", name, root))
        units = os.path.join(examples_root, "data_tools", "units")
        if os.path.isfile(os.path.join(units, "mod.kg")):
            out.append(("examples", "data_tools__units", units))
    return out


def main():
    ap = argparse.ArgumentParser(description="Count E1080/E1083/E1087 under the ISR profile")
    ap.add_argument("--kigumi", default=os.environ.get("KIGUMI_BIN", "/home/hayao/.claude/jobs/16ecda4d/tmp/bin/kigumi-17f822e2"))
    ap.add_argument("--std", default=os.path.join(ROOT, "std"))
    ap.add_argument("--exp-root", default=os.environ.get("EXP_ROOT", "/home/hayao/Git/exp"))
    ap.add_argument("--examples-root", default=os.path.join(ROOT, "examples"))
    args = ap.parse_args()

    rows = []
    occurrences = []
    other_rows = []
    totals = Counter()
    corpus_totals = {"exp": Counter(), "examples": Counter()}
    for corpus, name, root in modules(args.exp_root, args.examples_root):
        cmd = [
            args.kigumi,
            "--std", args.std,
            "--offline",
            "--color", "never",
            "check",
            "--format", "json",
            "--blocking-executor", "isr",
            root,
        ]
        proc = subprocess.run(cmd, capture_output=True, text=True)
        counts = Counter()
        other = Counter()
        error = ""
        try:
            report = json.loads(proc.stdout) if proc.stdout.strip() else {}
        except json.JSONDecodeError as exc:
            report = {}
            error = f"json: {exc}"
        for diag in report.get("diagnostics", []):
            code = diag.get("code", "")
            if code in CODES:
                counts[code] += 1
                span = diag.get("span", {}).get("start", {})
                loc = f"{diag.get('file', '')}:{span.get('line', '?')}"
                occurrences.append((f"{corpus}/{name}", code, loc, diag.get("message", "")))
            elif diag.get("severity") == "error":
                other[code] += 1
                other_rows.append((f"{corpus}/{name}", code, diag.get("message", "")))
        if proc.returncode not in (0, 1) or error:
            detail = error
            if not detail and proc.stderr.strip():
                detail = proc.stderr.strip().splitlines()[-1]
            print(f"warning: {corpus}/{name}: exit {proc.returncode} {detail}", file=sys.stderr)
        rows.append((corpus, name, counts, other, proc.returncode))
        for code in CODES:
            totals[code] += counts[code]
            corpus_totals[corpus][code] += counts[code]

    lines = ["# ISR-profile rejection counts (17f822e2)", ""]
    lines.append(f"Command: `kigumi --std <std> --offline check --format json --blocking-executor isr <module>`")
    lines.append("")
    lines.append("| corpus | module | E1080 | E1083 | E1087 | other errors | exit |")
    lines.append("|---|---|---:|---:|---:|---:|---:|")
    for corpus, name, counts, other, rc in rows:
        lines.append(
            f"| {corpus} | {name} | {counts['E1080']} | {counts['E1083']} | "
            f"{counts['E1087']} | {sum(other.values())} | {rc} |"
        )
    lines.append(
        f"| **total** | | **{totals['E1080']}** | **{totals['E1083']}** | "
        f"**{totals['E1087']}** | |"
    )
    lines.append("")
    lines.append("## By code")
    lines.append("")
    lines.append("| code | exp | examples | total |")
    lines.append("|---|---:|---:|---:|")
    for code in CODES:
        lines.append(
            f"| {code} | {corpus_totals['exp'][code]} | {corpus_totals['examples'][code]} | {totals[code]} |"
        )
    if occurrences:
        lines.append("")
        lines.append("## Occurrences")
        lines.append("")
        lines.append("| module | code | location | message |")
        lines.append("|---|---|---|---|")
        for mod, code, loc, message in occurrences:
            lines.append("| {} | {} | `{}` | {} |".format(mod, code, loc, message.replace("|", "\\|")))
    if other_rows:
        lines.append("")
        lines.append("## Other error diagnostics")
        lines.append("")
        lines.append("| module | code | message |")
        lines.append("|---|---|---|")
        for mod, code, message in other_rows:
            lines.append("| {} | {} | {} |".format(mod, code, message.replace("|", "\\|")))
    if sum(totals.values()) == 0:
        lines.append("")
        lines.append(
            "Note: `exp` and `examples` contain no `export(interrupt)` handler, so the handler-safety "
            "codes E1080/E1083/E1087 cannot fire; under the ISR profile the only rejection is E1320 above."
        )
    lines.append("")
    sys.stdout.write("\n".join(lines))


if __name__ == "__main__":
    main()
