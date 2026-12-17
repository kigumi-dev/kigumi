import { type BuildId, compare } from "./buildid";

export type HeadCheck = "ok" | "yanked" | "rollback";

// A head older than the last one seen is a rollback unless the last seen
// build is gone from the index: then it was withdrawn (yanked) and the index
// is taken as the new truth.
export function checkHead(
    head: BuildId | undefined,
    lastSeen: BuildId | undefined,
    indexCommits: ReadonlySet<string>,
): HeadCheck {
    if (!head || !lastSeen || compare(head, lastSeen) >= 0) {
        return "ok";
    }
    return indexCommits.has(lastSeen.commit) ? "rollback" : "yanked";
}
