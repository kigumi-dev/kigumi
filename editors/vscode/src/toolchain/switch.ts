export interface SwitchDeps {
    setCurrent(id: string | undefined): Promise<void>;
    setPrevious(id: string | undefined): Promise<void>;
    skip(id: string): Promise<void>;
    restart(): Promise<boolean>;
}

export interface SwitchResult {
    ok: boolean;
    // After a failed switch: whether the server came back on the fallback.
    recovered: boolean;
}

// Makes next the current build. If the server does not start, the previous
// build (or whatever the resolver falls back to) is started again and next is
// skipped for a while.
export async function switchBuild(
    deps: SwitchDeps,
    prevId: string | undefined,
    nextId: string,
): Promise<SwitchResult> {
    await deps.setPrevious(prevId);
    await deps.setCurrent(nextId);
    if (await restart()) {
        return { ok: true, recovered: true };
    }
    await deps.skip(nextId);
    await deps.setCurrent(prevId);
    return { ok: false, recovered: await restart() };

    async function restart(): Promise<boolean> {
        try {
            return await deps.restart();
        } catch {
            return false;
        }
    }
}
