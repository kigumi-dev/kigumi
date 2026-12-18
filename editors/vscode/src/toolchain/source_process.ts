import { type ChildProcess, spawn } from "node:child_process";
import * as path from "node:path";
import { CancelledError } from "./errors";
import { SourceOutputTail } from "./source_output";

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
        return Promise.reject(new CancelledError("source build cancelled"));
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
        const stdout = new SourceOutputTail();
        const output = new SourceOutputTail();
        let stopped: Error | undefined;
        let settled = false;
        let forceTimer: NodeJS.Timeout | undefined;
        const failure = (reason: Error): Error => {
            const message = output.text.trim()
                ? `${reason.message}\n${output.text.trim()}`
                : reason.message;
            return reason instanceof CancelledError
                ? new CancelledError(message)
                : new Error(message);
        };
        const clearPending = () => {
            clearTimeout(deadline);
            opts.signal?.removeEventListener("abort", onAbort);
        };
        const settleError = (err: Error) => {
            if (settled) return;
            settled = true;
            clearPending();
            reject(err);
        };
        const stop = (err: Error) => {
            if (stopped || settled) return;
            stopped = err;
            if (process.platform === "win32") {
                stopWindowsTree(child);
            } else {
                signalGroup(child, "SIGTERM");
                forceTimer = setTimeout(() => {
                    forceTimer = undefined;
                    signalGroup(child, "SIGKILL");
                }, 1000);
            }
            // A descendant that inherited stdout/stderr can keep the pipes
            // open after the direct child exits, so "close" may never fire.
            // Release the streams and settle without waiting for it.
            child.stdout?.destroy();
            child.stderr?.destroy();
            settleError(failure(err));
        };
        const onAbort = () =>
            stop(new CancelledError("source build cancelled"));
        const deadline = setTimeout(
            () => stop(new Error("source build timed out")),
            Math.max(1, opts.deadlineAt - Date.now()),
        );
        const collect = (text: string, isStdout: boolean) => {
            if (settled) return;
            output.append(text);
            if (isStdout) stdout.append(text);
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
            if (settled) return;
            settled = true;
            clearPending();
            clearTimeout(forceTimer);
            forceTimer = undefined;
            reject(
                new Error(
                    `cannot run ${path.basename(opts.command)}: ${err.message}`,
                ),
            );
        });
        child.on("close", (code, signal) => {
            if (settled) return;
            settled = true;
            clearPending();
            clearTimeout(forceTimer);
            forceTimer = undefined;
            if (stopped || code !== 0) {
                const reason =
                    stopped ??
                    new Error(
                        `${path.basename(opts.command)} failed (${signal ?? `exit ${code}`})`,
                    );
                reject(failure(reason));
            } else {
                resolve(stdout.text);
            }
        });
        opts.signal?.addEventListener("abort", onAbort, { once: true });
        if (opts.signal?.aborted) onAbort();
    });
};
