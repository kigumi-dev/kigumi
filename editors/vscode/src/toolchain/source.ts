import { createHash } from "node:crypto";
import * as fs from "node:fs";
import * as fsp from "node:fs/promises";
import * as path from "node:path";
import { loadBuildRecipe, resolveBuildStep } from "./build_recipe";
import { type BuildId, validCommit, validCommitTime } from "./buildid";
import { CancelledError } from "./errors";
import { checkUrl } from "./net";
import { findOnPath } from "./pathenv";
import { sourceEnvironment } from "./source_environment";
import { limitSourceOutput, SourceOutputTail } from "./source_output";
import { runSourceCommand, type SourceRunner } from "./source_process";

export interface SourceBuildOptions {
    build: BuildId & { compat?: string };
    repository: string;
    workDir: string;
    cacheRoot: string;
    destination: string;
    signal?: AbortSignal;
    onProgress?: (message: string) => void;
    onOutput?: (text: string) => void;
}

export interface SourceDependencies {
    findOnPath?: typeof findOnPath;
    run?: SourceRunner;
    environment?: NodeJS.ProcessEnv;
    deadlineMs?: number;
}

export const sourceDeadlineMs = 10 * 60_000;

function outside(root: string, child: string): boolean {
    const relative = path.relative(root, child);
    return (
        relative.startsWith(`..${path.sep}`) ||
        relative === ".." ||
        path.isAbsolute(relative)
    );
}

async function verifyCheckout(
    git: (args: string[]) => Promise<string>,
    build: BuildId,
): Promise<void> {
    const identity = await git([
        "show",
        "--no-patch",
        "--format=%H%n%cI",
        "HEAD",
    ]);
    const [commit, time] = identity.trim().split(/\r?\n/);
    if (
        commit !== build.commit ||
        Date.parse(time) !== Date.parse(build.commitTime)
    ) {
        throw new Error(
            "source checkout does not match the requested commit and commit time",
        );
    }
    if (
        (
            await git(["status", "--porcelain=v1", "--untracked-files=all"])
        ).trim()
    ) {
        throw new Error("source checkout contains modified or untracked files");
    }
}

export function createSourceBuilder(deps: SourceDependencies = {}) {
    return async (opts: SourceBuildOptions): Promise<{ sha256: string }> => {
        if (
            !validCommit(opts.build.commit) ||
            !validCommitTime(opts.build.commitTime)
        ) {
            throw new Error("invalid source build identity");
        }
        checkUrl(opts.repository);
        const deadlineAt = Date.now() + (deps.deadlineMs ?? sourceDeadlineMs);
        const checkActive = () => {
            if (opts.signal?.aborted)
                throw new CancelledError("source build cancelled");
            if (Date.now() >= deadlineAt)
                throw new Error("source build timed out");
        };
        checkActive();
        const work = path.resolve(opts.workDir);
        const cache = path.resolve(opts.cacheRoot);
        const source = path.join(work, "source");
        const output = path.resolve(opts.destination);
        if (!outside(source, output)) {
            throw new Error(
                "source build output must be outside the source checkout",
            );
        }
        const env = sourceEnvironment(
            work,
            cache,
            deps.environment ?? process.env,
        );
        const find = deps.findOnPath ?? findOnPath;
        const gitPath = await find("git", env.PATH);
        if (!gitPath)
            throw new Error(
                "source build requires Git on PATH; install Git and try again",
            );
        checkActive();
        await fsp.mkdir(work, { recursive: true });
        await fsp.mkdir(source);
        for (const dir of [
            env.GOCACHE!,
            env.GOMODCACHE!,
            env.GOPATH!,
            env.GOTMPDIR!,
        ]) {
            await fsp.mkdir(dir, { recursive: true });
        }
        await fsp.mkdir(path.dirname(output), { recursive: true });
        const log = fs.openSync(path.join(work, "build.log"), "wx");
        const logTail = new SourceOutputTail();
        const streamOutput = limitSourceOutput(opts.onOutput);
        const onOutput = (text: string) => {
            logTail.append(text);
            const bytes = Buffer.from(logTail.text);
            let written = 0;
            while (written < bytes.length) {
                written += fs.writeSync(
                    log,
                    bytes,
                    written,
                    bytes.length - written,
                    written,
                );
            }
            fs.ftruncateSync(log, bytes.length);
            streamOutput(text);
        };
        const run = deps.run ?? runSourceCommand;
        const command = async (
            executable: string,
            args: string[],
            cwd = source,
            commandEnv = env,
        ) => {
            checkActive();
            onOutput(`> ${path.basename(executable)} ${args.join(" ")}\n`);
            return run({
                command: path.resolve(executable),
                args,
                cwd,
                env: commandEnv,
                deadlineAt,
                signal: opts.signal,
                onOutput,
            });
        };
        const git = (args: string[]) =>
            command(gitPath, ["-c", "core.autocrlf=false", ...args]);
        try {
            opts.onProgress?.("Fetching source");
            await git(["init", "--quiet", "--template="]);
            await git([
                "fetch",
                "--depth=1",
                "--no-tags",
                "--no-recurse-submodules",
                "--",
                opts.repository,
                opts.build.commit,
            ]);
            await git(["checkout", "--quiet", "--detach", opts.build.commit]);
            await verifyCheckout(git, opts.build);
            const recipe = await loadBuildRecipe(source);
            const tools = new Map<string, string>();
            const missing: string[] = [];
            for (const tool of recipe.tools) {
                const executable = await find(tool, env.PATH);
                if (executable) tools.set(tool, executable);
                else missing.push(tool);
            }
            if (missing.length) {
                throw new Error(
                    `source build requires ${missing.join(", ")} on PATH; install the missing tools and try again`,
                );
            }
            const context = {
                source,
                work,
                cache,
                output,
                os: env.GOOS!,
                arch: env.GOARCH!,
            };
            for (const step of recipe.steps) {
                const resolved = resolveBuildStep(step, context);
                opts.onProgress?.(`Building source with ${resolved.tool}`);
                await command(
                    tools.get(resolved.tool)!,
                    resolved.args,
                    resolved.cwd,
                    { ...env, ...resolved.env },
                );
            }
            await verifyCheckout(git, opts.build);
            checkActive();
            let produced: fs.Stats;
            try {
                produced = await fsp.stat(output);
            } catch (err) {
                if ((err as NodeJS.ErrnoException).code !== "ENOENT") throw err;
                throw new Error(
                    "source build did not produce an executable file",
                );
            }
            if (!produced.isFile()) {
                throw new Error(
                    "source build did not produce an executable file",
                );
            }
            await fsp.chmod(output, 0o755);
            const hash = createHash("sha256");
            for await (const chunk of fs.createReadStream(output)) {
                checkActive();
                hash.update(chunk);
            }
            checkActive();
            return { sha256: hash.digest("hex") };
        } finally {
            fs.closeSync(log);
        }
    };
}

export const buildSource = createSourceBuilder();
