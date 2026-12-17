import { type BuildId, display, parseCommitTime } from "./buildid";
import { type Channel, type Index, type IndexBuild, pickLatest } from "./index";
import type { Platform } from "./platform";

export const checkIntervalMs = 24 * 60 * 60 * 1000;
export const skipTtlMs = 24 * 60 * 60 * 1000;
export const maxFutureMs = 24 * 60 * 60 * 1000;

export function dueForCheck(
    lastCheck: number | undefined,
    now: number,
): boolean {
    return (
        lastCheck === undefined ||
        lastCheck > now ||
        now - lastCheck >= checkIntervalMs
    );
}

// An equal commit time with a different hash is not an update.
export function decideUpdate(opts: {
    index: Index;
    channel: Channel;
    platform: Platform;
    compat?: string;
    current: BuildId;
    skipped: readonly string[];
}): IndexBuild | undefined {
    const { build } = pickLatest(opts.index, opts);
    if (!build || opts.skipped.includes(display(build))) {
        return undefined;
    }
    return parseCommitTime(build.commitTime) >
        parseCommitTime(opts.current.commitTime)
        ? build
        : undefined;
}

export function changesUrl(from: BuildId, to: BuildId): string {
    return `https://github.com/kigumi-dev/kigumi/compare/${from.commit}...${to.commit}`;
}

export interface SkipEntry {
    id: string;
    until: number;
}

function entries(list: unknown, now: number): SkipEntry[] {
    if (!Array.isArray(list)) {
        return [];
    }
    return list.filter(
        (e): e is SkipEntry =>
            typeof e === "object" &&
            e !== null &&
            typeof e.id === "string" &&
            typeof e.until === "number" &&
            e.until > now,
    );
}

export function activeSkips(list: unknown, now: number): string[] {
    return entries(list, now).map((e) => e.id);
}

export function addSkip(list: unknown, id: string, now: number): SkipEntry[] {
    return [
        ...entries(list, now).filter((e) => e.id !== id),
        { id, until: now + skipTtlMs },
    ];
}

export function removeSkip(
    list: unknown,
    id: string,
    now: number,
): SkipEntry[] {
    return entries(list, now).filter((e) => e.id !== id);
}

// A head dated far in the future would freeze the rollback check for good.
export function headInFuture(head: BuildId | undefined, now: number): boolean {
    return (
        head !== undefined &&
        parseCommitTime(head.commitTime) > now + maxFutureMs
    );
}
