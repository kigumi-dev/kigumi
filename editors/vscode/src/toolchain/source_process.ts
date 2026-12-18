import { spawn, type ChildProcess } from "node:child_process";
import * as path from "node:path";

export interface SourceCommand {
    command: string;
    args: string[];
    cwd: string;
    env: NodeJS.ProcessEnv;
    deadlineAt: number;
    signal?: AbortSignal;
    onOutput?: (text: string) => void;
}

export type SourceRunner = (command: SourceCommand) => Promise<string>;

const outputLimit = 64 * 1024;

function signalGroup(child: ChildProcess, signal: NodeJS.Signals): void {
    if (child.pid === undefined) return;
    try {
        process.kill(-child.pid, signal);
    } catch (err) {
        if ((err as NodeJS.ErrnoException).code !== "ESRCH") {
            child.kill(signal);
        }
    }
}

function stopWindowsTree(child: ChildProcess): void {
    if (child.pid === undefined) return;
    const command = path.join(
        process.env.SystemRoot ?? "C:\\Windows",
        "System32",
        "taskkill.exe",
    );
    const killer = spawn(command, ["/pid", String(child.pid), "/t", "/f"], {
        windowsHide: true,
        stdio: "ignore",
    });
    killer.on("error", () => child.kill("SIGKILL"));
    killer.on("exit", (code) => {
        if (code !== 0) child.kill("SIGKILL");
    });
}

export const runSourceCommand: SourceRunner = (opts) => {
    if (opts.signal?.aborted) {
        return Promise.reject(new Error("source build cancelled"));
    }
    if (Date.now() >= opts.deadlineAt) {
        return Promise.reject(new Error("source build timed out"));
    }
    return new Promise((resolve, reject) => {
        const child = spawn(opts.command, opts.args, {
            cwd: opts.cwd,
            env: opts.env,
            stdio: ["ignore", "pipe", "pipe"],
            windowsHide: true,
            detached: process.platform !== "win32",
        });
        let stdout = "";
        let output = "";
        let stopped: Error | undefined;
        let forceTimer: NodeJS.Timeout | undefined;
        const stop = (err: Error) => {
            if (stopped) return;
            stopped = err;
            if (process.platform === "win32") {
                stopWindowsTree(child);
            } else {
                signalGroup(child, "SIGTERM");
                forceTimer = setTimeout(
                    () => signalGroup(child, "SIGKILL"),
                    1000,
                );
            }
        };
        const onAbort = () => stop(new Error("source build cancelled"));
        const deadline = setTimeout(
            () => stop(new Error("source build timed out")),
            Math.max(1, opts.deadlineAt - Date.now()),
        );
        const dispose = () => {
            clearTimeout(deadline);
            clearTimeout(forceTimer);
            opts.signal?.removeEventListener("abort", onAbort);
            if (stopped && process.platform !== "win32") {
                signalGroup(child, "SIGKILL");
            }
        };
        const collect = (text: string, isStdout: boolean) => {
            output = (output + text).slice(-outputLimit);
            if (isStdout) stdout = (stdout + text).slice(-outputLimit);
            try {
                opts.onOutput?.(text);
            } catch (err) {
                stop(err instanceof Error ? err : new Error(String(err)));
            }
        };
        child.stdout.setEncoding("utf8");
        child.stderr.setEncoding("utf8");
        child.stdout.on("data", (text: string) => collect(text, true));
        child.stderr.on("data", (text: string) => collect(text, false));
        child.on("error", (err) => {
            dispose();
            reject(
                new Error(
                    `cannot run ${path.basename(opts.command)}: ${err.message}`,
                ),
            );
        });
        child.on("close", (code, signal) => {
            dispose();
            if (stopped || code !== 0) {
                const reason =
                    stopped?.message ??
                    `${path.basename(opts.command)} failed (${signal ?? `exit ${code}`})`;
                reject(
                    new Error(
                        output.trim() ? `${reason}\n${output.trim()}` : reason,
                    ),
                );
            } else {
                resolve(stdout);
            }
        });
        opts.signal?.addEventListener("abort", onAbort, { once: true });
        if (opts.signal?.aborted) onAbort();
    });
};
