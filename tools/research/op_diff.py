#!/usr/bin/env python3
import argparse
import json
import sys
from collections import Counter

FACTS = [
    "allocate",
    "release",
    "block",
    "suspend",
    "panic",
    "perform I/O",
    "synchronize",
    "spawn a task",
]


def fact_map(entry):
    return {f["fact"]: bool(f.get("unknown")) for f in (entry.get("facts") or [])}


def diff_entry(old, new):
    a, b = fact_map(old), fact_map(new)
    improve = []
    regress = []
    for fact in FACTS:
        in_a, in_b = fact in a, fact in b
        if not in_a and not in_b:
            continue
        if not in_a:
            regress.append(f"+{fact}" + ("(unknown)" if b[fact] else ""))
        elif not in_b:
            improve.append(f"-{fact}" + ("(unknown)" if a[fact] else ""))
        elif a[fact] != b[fact]:
            if b[fact]:
                regress.append(f"{fact}: known->unknown")
            else:
                improve.append(f"{fact}: unknown->known")
    for field in ("unresolved", "untrusted"):
        va, vb = bool(old.get(field)), bool(new.get(field))
        if va != vb:
            text = f"{field}: {str(va).lower()}->{str(vb).lower()}"
            (regress if vb else improve).append(text)
    if not regress and not improve:
        return None, ""
    direction = "mixed" if regress and improve else ("regress" if regress else "improve")
    return direction, "; ".join(regress + improve)


def pair_entries(old_sec, new_sec, corpus, module_wise):
    out = []
    if not module_wise:
        old_sec = old_sec if isinstance(old_sec, dict) else {}
        new_sec = new_sec if isinstance(new_sec, dict) else {}
        out.append((corpus, old_sec, new_sec))
        return out
    if not isinstance(old_sec, dict):
        old_sec = {}
    if not isinstance(new_sec, dict):
        new_sec = {}
    for mod in sorted(set(old_sec) | set(new_sec)):
        old_entries = {
            k: v for k, v in old_sec.get(mod, {}).items() if not k.startswith("std/")
        }
        new_entries = {
            k: v for k, v in new_sec.get(mod, {}).items() if not k.startswith("std/")
        }
        out.append((f"{corpus}/{mod}", old_entries, new_entries))
    return out


def compare(old, new):
    summary = {}
    rows = []
    added_rows = []
    for corpus, module_wise in (("std", False), ("exp", True), ("examples", True)):
        sections = pair_entries(old.get(corpus, {}), new.get(corpus, {}), corpus, module_wise)
        counts = Counter()
        for label, old_entries, new_entries in sections:
            old_keys, new_keys = set(old_entries), set(new_entries)
            for key in sorted(new_keys - old_keys):
                counts["added"] += 1
                added_rows.append((label, "added", key))
            for key in sorted(old_keys - new_keys):
                counts["removed"] += 1
                added_rows.append((label, "removed", key))
            for key in sorted(old_keys & new_keys):
                direction, changes = diff_entry(old_entries[key], new_entries[key])
                if direction is None:
                    continue
                counts[direction] += 1
                rows.append((label, key, direction, changes))
        summary[corpus] = counts
    return summary, rows, added_rows


def render(old_path, new_path, summary, rows, added_rows):
    lines = ["# Operation summary diff", ""]
    lines.append(f"Old: `{old_path}`")
    lines.append(f"New: `{new_path}`")
    lines.append("")
    lines.append("`exp` and `examples` compare own (non-`std/`) functions per module.")
    lines.append("")
    lines.append("## Summary")
    lines.append("")
    lines.append("| corpus | added | removed | improve | regress | mixed |")
    lines.append("|---|---:|---:|---:|---:|---:|")
    for corpus in ("std", "exp", "examples"):
        c = summary[corpus]
        lines.append(
            f"| {corpus} | {c['added']} | {c['removed']} | {c['improve']} | "
            f"{c['regress']} | {c['mixed']} |"
        )
    lines.append("")
    lines.append("## Changed functions")
    lines.append("")
    if not rows:
        lines.append("No summary changes.")
    else:
        lines.append("| corpus | function | direction | changes |")
        lines.append("|---|---|---|---|")
        for label, key, direction, changes in rows:
            lines.append(f"| {label} | `{key}` | {direction} | {changes} |")
    if added_rows:
        lines.append("")
        lines.append("## Added / removed functions")
        lines.append("")
        lines.append("| corpus | change | function |")
        lines.append("|---|---|---|")
        for label, change, key in added_rows:
            lines.append(f"| {label} | {change} | `{key}` |")
    lines.append("")
    return "\n".join(lines)


def main():
    ap = argparse.ArgumentParser(description="Diff two operation-summary baseline JSON files")
    ap.add_argument("old")
    ap.add_argument("new")
    ap.add_argument("--json", action="store_true", help="print machine-readable diff")
    args = ap.parse_args()
    with open(args.old) as f:
        old = json.load(f)
    with open(args.new) as f:
        new = json.load(f)
    summary, rows, added_rows = compare(old, new)
    if args.json:
        json.dump(
            {
                "summary": {k: dict(v) for k, v in summary.items()},
                "changed": [
                    {"corpus": l, "function": k, "direction": d, "changes": c}
                    for l, k, d, c in rows
                ],
                "addedRemoved": [
                    {"corpus": l, "change": ch, "function": k} for l, ch, k in added_rows
                ],
            },
            sys.stdout,
            indent=1,
            sort_keys=True,
        )
        sys.stdout.write("\n")
        return
    sys.stdout.write(render(args.old, args.new, summary, rows, added_rows))


if __name__ == "__main__":
    main()
