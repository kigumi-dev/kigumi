import { spawn } from "node:child_process";
import type { BuildId } from "./buildid";
import { display, validCommit, validCommitTime } from "./buildid";

export interface VersionInfo {
    commit: string;
    commitTime?: string;
    dirty: boolean;
    compat?: string;
    display: string;
}

export type Probe =
    | { kind: "ok"; info: VersionInfo }
    | { kind: "unknown" }
    | { kind: "missing" }
    | { kind: "denied" }
    | { kind: "timeout" };

export function verifyBuildVersion(
    probe: Probe,
    build: BuildId & { compat?: string },
): void {
    if (
        probe.kind !== "ok" ||
        !validCommit(probe.info.commit) ||
        probe.info.commit !== build.commit ||
        probe.info.dirty ||
        !probe.info.commitTime ||
        !validCommitTime(probe.info.commitTime) ||
        Date.parse(probe.info.commitTime) !== Date.parse(build.commitTime) ||
        (build.compat !== undefined && probe.info.compat !== build.compat)
    ) {
        throw new Error(
            `the downloaded binary does not report the clean build ${display(build)}`,
        );
    }
}

export function parseVersionJson(text: string): VersionInfo | undefined {
    let v: unknown;
    try {
        v = JSON.parse(text);
    } catch {
        return undefined;
    }
    if (typeof v !== "object" || v === null) {
        return undefined;
    }
    const o = v as Record<string, unknown>;
    if (typeof o.commit !== "string" || o.commit === "") {
        return undefined;
    }
    const commitTime =
        typeof o.commitTime === "string" && !o.commitTime.startsWith("0001")
            ? o.commitTime
            : undefined;
    const compat = typeof o.compat === "string" ? o.compat : undefined;
    const dirty = o.dirty === true;
    let shown = typeof o.display === "string" ? o.display : "";
    if (shown === "") {
        shown =
            commitTime && o.commit !== "unknown"
                ? display({ commit: o.commit, commitTime })
                : o.commit.slice(0, 12);
    }
    return { commit: o.commit, commitTime, dirty, compat, display: shown };
}

// Older binaries only print `kigumi version <release> <commit12> [dirty]`.
export function parseVersionText(text: string): VersionInfo | undefined {
    const m = /version\s+\S+\s+([0-9a-f]{7,40})(\s+dirty)?/.exec(text);
    if (!m) {
        return undefined;
    }
    return {
        commit: m[1],
        dirty: m[2] !== undefined,
        display: m[1].slice(0, 12),
    };
}

const maxOutput = 64 << 10;

interface RunResult {
    ok: boolean;
    missing: boolean;
    denied: boolean;
    timedOut: boolean;
    stdout: string;
}

// The deadline covers the whole process, and the child is killed with
// SIGKILL so a binary that ignores SIGTERM cannot hold the caller.
function run(
    command: string,
    args: string[],
    deadline: number,
): Promise<RunResult> {
    return new Promise((resolve) => {
        const result: RunResult = {
            ok: false,
            missing: false,
            denied: false,
            timedOut: false,
            stdout: "",
        };
        let settled = false;
        const finish = () => {
            if (!settled) {
                settled = true;
                clearTimeout(timer);
                resolve(result);
            }
        };
        const child = spawn(command, args, {
            stdio: ["ignore", "pipe", "ignore"],
            windowsHide: true,
        });
        const timer = setTimeout(
            () => {
                result.timedOut = true;
                child.kill("SIGKILL");
                finish();
            },
            Math.max(1, deadline - Date.now()),
        );
        child.stdout.on("data", (d: Buffer) => {
            if (result.stdout.length < maxOutput) {
                result.stdout += d.toString("utf8");
            } else {
                child.kill("SIGKILL");
            }
        });
        child.on("error", (err) => {
            const code = (err as NodeJS.ErrnoException).code;
            result.missing = code === "ENOENT";
            result.denied = code === "EACCES" || code === "EINVAL";
            finish();
        });
        child.on("close", (code) => {
            result.ok = code === 0 && result.stdout.length <= maxOutput;
            finish();
        });
    });
}

export async function probeVersion(
    command: string,
    timeoutMs = 5000,
): Promise<Probe> {
    const deadline = Date.now() + timeoutMs;
    const json = await run(command, ["version", "--json"], deadline);
    if (json.missing) {
        return { kind: "missing" };
    }
    if (json.denied) {
        return { kind: "denied" };
    }
    if (json.ok) {
        const info = parseVersionJson(json.stdout);
        if (info) {
            return { kind: "ok", info };
        }
    }
    if (json.timedOut) {
        return { kind: "timeout" };
    }
    const text = await run(command, ["--version"], deadline);
    if (text.missing) {
        return { kind: "missing" };
    }
    if (text.denied) {
        return { kind: "denied" };
    }
    if (text.timedOut) {
        return { kind: "timeout" };
    }
    const info = text.ok ? parseVersionText(text.stdout) : undefined;
    return info ? { kind: "ok", info } : { kind: "unknown" };
}

export function infoBuild(info: VersionInfo): BuildId | undefined {
    return info.commitTime && info.commit !== "unknown"
        ? { commit: info.commit, commitTime: info.commitTime }
        : undefined;
}
