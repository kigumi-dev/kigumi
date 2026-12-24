#!/usr/bin/env python3
import argparse
import json
import sys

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


def summary_text(summary):
    facts = {f["fact"]: bool(f.get("unknown")) for f in (summary.get("facts") or [])}
    parts = []
    for fact in FACTS:
        if fact not in facts:
            continue
        parts.append(fact + ("?" if facts[fact] else ""))
    text = ", ".join(parts) if parts else "none"
    extras = []
    if summary.get("unresolved"):
        extras.append("unresolved")
    if summary.get("untrusted"):
        extras.append("untrusted")
    contracts = summary.get("contracts") or []
    if contracts:
        extras.append("contracts=" + ";".join(contracts))
    if extras:
        text += " [" + ", ".join(extras) + "]"
    return text


def main():
    ap = argparse.ArgumentParser(description="Render bodiless public std functions as markdown")
    ap.add_argument("bodiless", help="JSON written by opdump --bodiless-out")
    ap.add_argument("--baseline", help="optional baseline JSON for count cross-check")
    args = ap.parse_args()
    with open(args.bodiless) as f:
        data = json.load(f)
    rows = []
    for key, e in data.items():
        name = f"{e['owner']}.{e['name']}" if e.get("owner") else e["name"]
        rows.append((e["pkg"], name, key, e))
    rows.sort(key=lambda r: (r[0], r[1], r[2]))

    pure = sum(1 for _, _, _, e in rows if e.get("pure"))
    blocking = sum(1 for _, _, _, e in rows if e.get("blocking"))
    untrusted = sum(1 for _, _, _, e in rows if e["summary"].get("untrusted"))
    unknown = sum(
        1 for _, _, _, e in rows if any(f.get("unknown") for f in (e["summary"].get("facts") or []))
    )

    lines = ["# Bodiless public std functions", ""]
    lines.append(f"Total: {len(rows)} bodiless public std fn entities.")
    lines.append(
        f"pure: {pure}; blocking: {blocking}; untrusted summary: {untrusted}; with an unknown fact: {unknown}."
    )
    if args.baseline:
        with open(args.baseline) as f:
            base = json.load(f)
        std = base.get("std", {})
        base_untrusted = {k for k, v in std.items() if v.get("untrusted")}
        overlap = len(base_untrusted & set(data))
        lines.append("")
        lines.append(
            f"Baseline cross-check: std untrusted functions = {len(base_untrusted)}; "
            f"bodiless entries marked untrusted = {untrusted}; intersection = {overlap}. "
            "The baseline flips `untrusted` on every function that reaches an untrusted bodiless callee, "
            "not only on the bodiless declarations themselves."
        )
    lines.append("")
    lines.append("`?` marks a fact whose cause is unknown; `blocking?` means declared `@blocking` or a direct blocking primitive.")
    lines.append("")
    lines.append("| pkg | name | pure? | blocking? | current summary |")
    lines.append("|---|---|---|---|---|")
    for pkg, name, _, e in rows:
        lines.append(
            f"| `{pkg}` | `{name}` | {'yes' if e.get('pure') else 'no'} | "
            f"{'yes' if e.get('blocking') else 'no'} | {summary_text(e['summary'])} |"
        )
    lines.append("")
    sys.stdout.write("\n".join(lines))


if __name__ == "__main__":
    main()
