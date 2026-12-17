export interface BuildId {
    commit: string;
    commitTime: string;
}

export function validCommit(c: string): boolean {
    return /^[0-9a-f]{40}$/.test(c);
}

export function validCommitTime(t: string): boolean {
    return (
        /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)$/.test(t) &&
        !Number.isNaN(Date.parse(t))
    );
}

export function validBuildDir(id: string): boolean {
    return /^\d{4}-\d\d-\d\d-[0-9a-f]{12}$/.test(id);
}

const hexRe = /^[0-9a-f]+$/;
const minAbbrev = 4;

export function parseCommitTime(value: string): number {
    const ms = Date.parse(value);
    if (Number.isNaN(ms)) {
        throw new Error(`invalid commit time: ${JSON.stringify(value)}`);
    }
    return ms;
}

function utcDate(commitTime: string): string {
    return new Date(parseCommitTime(commitTime)).toISOString().slice(0, 10);
}

export function short(commit: string): string {
    return commit.slice(0, 12);
}

// Display form and store directory name: <yyyy-mm-dd>-<12hex>.
export function display(build: BuildId): string {
    return `${utcDate(build.commitTime)}-${short(build.commit)}`;
}

// Release asset stamp: <yyyymmdd>-<12hex>.
export function assetStamp(build: BuildId): string {
    return display(build).replace(/^(\d{4})-(\d\d)-(\d\d)/, "$1$2$3");
}

export function parseDisplay(
    name: string,
): { date: string; prefix: string } | undefined {
    const m = /^(\d{4}-\d\d-\d\d)-([0-9a-f]{12})$/.exec(name);
    return m ? { date: m[1], prefix: m[2] } : undefined;
}

// Oldest first: commit time, then commit hash as the tie-break.
export function compare(a: BuildId, b: BuildId): number {
    const dt = parseCommitTime(a.commitTime) - parseCommitTime(b.commitTime);
    if (dt !== 0) {
        return dt < 0 ? -1 : 1;
    }
    if (a.commit === b.commit) {
        return 0;
    }
    return a.commit < b.commit ? -1 : 1;
}

export function newestFirst<T extends BuildId>(builds: readonly T[]): T[] {
    return [...builds].sort((a, b) => compare(b, a));
}

export function isNewer(a: BuildId, b: BuildId): boolean {
    return compare(a, b) > 0;
}

export function normalizeHash(input: string): string {
    return input.trim().toLowerCase();
}

export function validHashInput(input: string): boolean {
    const h = normalizeHash(input);
    return h.length >= minAbbrev && h.length <= 40 && hexRe.test(h);
}

export type PrefixMatch<T> =
    | { kind: "found"; build: T }
    | { kind: "none" }
    | { kind: "ambiguous"; candidates: T[] }
    | { kind: "invalid" };

export function matchesPrefix(commit: string, prefix: string): boolean {
    return validHashInput(prefix) && commit.startsWith(normalizeHash(prefix));
}

export function resolveAbbrev<T extends BuildId>(
    builds: readonly T[],
    input: string,
): PrefixMatch<T> {
    if (!validHashInput(input)) {
        return { kind: "invalid" };
    }
    const hits = builds.filter((b) => matchesPrefix(b.commit, input));
    const distinct = new Set(hits.map((b) => b.commit));
    if (distinct.size === 0) {
        return { kind: "none" };
    }
    if (distinct.size > 1) {
        return { kind: "ambiguous", candidates: hits };
    }
    return { kind: "found", build: hits[0] };
}
