#!/usr/bin/env python3
import argparse
import json
import sys
from collections import Counter, defaultdict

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


def summarize(entries):
    c = Counter()
    c["functions"] = len(entries)
    any_unknown = unresolved = untrusted = no_facts = 0
    for entry in entries:
        facts = entry.get("facts") or []
        if any(f.get("unknown") for f in facts):
            any_unknown += 1
        if entry.get("unresolved"):
            unresolved += 1
        if entry.get("untrusted"):
            untrusted += 1
        if not facts:
            no_facts += 1
        for f in facts:
            c["fact:" + f["fact"]] += 1
            if f.get("unknown"):
                c["unknown:" + f["fact"]] += 1
    c["anyUnknownFact"] = any_unknown
    c["unresolved"] = unresolved
    c["untrusted"] = untrusted
    c["noFacts"] = no_facts
    return dict(sorted(c.items()))


def own_entries(section):
    pairs = []
    for mod in sorted(section):
        for key, entry in section[mod].items():
            if key.startswith("std/"):
                continue
            pairs.append((key, entry))
    return pairs


def corpus_pairs(data):
    std = list(data.get("std", {}).items())
    return {
        "std": std,
        "exp": own_entries(data.get("exp", {})),
        "examples": own_entries(data.get("examples", {})),
    }


def stats_block(data):
    pairs = corpus_pairs(data)
    return {
        "std": summarize([e for _, e in pairs["std"]]),
        "expOwnPackages": summarize([e for _, e in pairs["exp"]]),
        "examplesOwnPackages": summarize([e for _, e in pairs["examples"]]),
    }


def package_of(key):
    slash = key.rfind("/")
    rest = key[slash + 1:]
    dot = rest.find(".")
    return key[: slash + 1] + (rest[:dot] if dot >= 0 else rest)


def pct(part, total):
    return "n/a" if total == 0 else f"{100.0 * part / total:.1f}%"


def causes_for(data):
    causes = data.get("causes")
    if not isinstance(causes, dict):
        return None
    blocks = [("std", causes.get("std", {}))]
    for corpus in ("exp", "examples"):
        for mod in sorted(causes.get(corpus, {})):
            fns = {
                key: facts
                for key, facts in causes[corpus][mod].items()
                if not key.startswith("std/")
            }
            blocks.append((corpus, fns))
    return blocks


def render_causes(data):
    causes = causes_for(data)
    lines = []
    if causes is None:
        lines.append("No cause data in this baseline (regenerate with `op_baseline.sh`).")
        return lines
    funcs = defaultdict(lambda: Counter())
    facts = defaultdict(lambda: Counter())
    for corpus, entries in causes:
        for _, by_fact in entries.items():
            labels = set(by_fact.values())
            for label in labels:
                funcs[label][corpus] += 1
            for label in by_fact.values():
                facts[label][corpus] += 1
    labels = sorted(
        set(funcs) | set(facts),
        key=lambda l: (-sum(funcs[l].values()), -sum(facts[l].values()), l),
    )[:20]
    if not labels:
        lines.append("No unknown facts with cause labels.")
        return lines
    lines.append("| callee / cause | functions | unknown facts | std | exp | examples |")
    lines.append("|---|---:|---:|---:|---:|---:|")
    for label in labels:
        lines.append(
            f"| `{label}` | {sum(funcs[label].values())} | {sum(facts[label].values())} | "
            f"{funcs[label]['std']} | {funcs[label]['exp']} | {funcs[label]['examples']} |"
        )
    lines.append("")
    lines.append("A function counts once per distinct cause label; `unknown facts` counts fact entries.")
    return lines


def render_markdown(data, path):
    pairs = corpus_pairs(data)
    lines = ["# Operation summary statistics", ""]
    lines.append(f"Source: `{path}`")
    lines.append("")
    lines.append(
        "Unknown rate is functions with at least one `unknown` fact over public functions; "
        "exp and examples use their own (non-`std/`) functions, summed per module."
    )
    lines.append("")
    lines.append("## Unknown rate")
    lines.append("")
    lines.append("| corpus | functions | any unknown fact | unknown rate | unresolved | untrusted | no facts |")
    lines.append("|---|---:|---:|---:|---:|---:|---:|")
    for name in ("std", "exp", "examples"):
        entries = [e for _, e in pairs[name]]
        s = summarize(entries)
        lines.append(
            f"| {name} | {s['functions']} | {s['anyUnknownFact']} | "
            f"{pct(s['anyUnknownFact'], s['functions'])} | {s['unresolved']} | "
            f"{s['untrusted']} | {s['noFacts']} |"
        )

    lines.append("")
    lines.append("## Per-fact unknown / maybe")
    lines.append("")
    lines.append(
        "| fact | std maybe | std unknown | exp maybe | exp unknown | examples maybe | examples unknown |"
    )
    lines.append("|---|---:|---:|---:|---:|---:|---:|")
    per = {}
    for name in ("std", "exp", "examples"):
        s = summarize([e for _, e in pairs[name]])
        per[name] = s
    for fact in FACTS:
        row = [f"`{fact}`"]
        for name in ("std", "exp", "examples"):
            row.append(str(per[name].get("fact:" + fact, 0)))
            row.append(str(per[name].get("unknown:" + fact, 0)))
        lines.append("| " + " | ".join(row) + " |")

    lines.append("")
    lines.append("## Top-20 unknown causes by callee")
    lines.append("")
    lines.extend(render_causes(data))

    lines.append("")
    lines.append("## Per-package unknown rate")
    lines.append("")
    lines.append("| corpus | package | functions | unknown | rate |")
    lines.append("|---|---|---:|---:|---:|")
    for name in ("std", "exp", "examples"):
        by_pkg = defaultdict(list)
        for key, entry in pairs[name]:
            by_pkg[package_of(key)].append(entry)
        for pkg in sorted(by_pkg):
            entries = by_pkg[pkg]
            s = summarize(entries)
            lines.append(
                f"| {name} | `{pkg}` | {s['functions']} | {s['anyUnknownFact']} | "
                f"{pct(s['anyUnknownFact'], s['functions'])} |"
            )
    lines.append("")
    return "\n".join(lines)


def main():
    ap = argparse.ArgumentParser(description="Summarize an operation-summary baseline JSON")
    ap.add_argument("baseline")
    ap.add_argument("--json-stats", action="store_true", help="print the baseline stats block as JSON")
    args = ap.parse_args()
    with open(args.baseline) as f:
        data = json.load(f)
    if args.json_stats:
        json.dump(stats_block(data), sys.stdout, indent=1, sort_keys=True)
        sys.stdout.write("\n")
        return
    sys.stdout.write(render_markdown(data, args.baseline))


if __name__ == "__main__":
    main()
