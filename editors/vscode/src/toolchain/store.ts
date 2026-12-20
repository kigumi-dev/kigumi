import { randomBytes } from "node:crypto";
import * as fsp from "node:fs/promises";
import * as path from "node:path";
import { prepareArchive } from "./archive_install";
import {
    type BuildId,
    display,
    matchesPrefix,
    validBuildDir,
    validCommit,
    validCommitTime,
} from "./buildid";
import type { IndexBuild, Manifest } from "./index";
import type { Get } from "./net";
import { binaryName, type Platform } from "./platform";
import { buildSource } from "./source";
import { publishPackage, recoveryPrefix } from "./store_publish";

export const maxInstalled = 5;

export interface StoredManifest extends BuildId {
    compat?: string;
    os: string;
    arch: string;
    url: string;
    sha256: string;
    installedAt: string;
    lastUsedAt: string;
    obtained: "release" | "source";
}

export interface InstalledBuild extends BuildId {
    id: string;
    dir: string;
    bin: string;
    compat?: string;
    lastUsedAt: string;
}

export interface InstallOptions {
    build: IndexBuild;
    manifest: Manifest;
    platform: Platform;
    get: Get;
    // Runs the unpacked binary before it is moved into place.
    verify?: (bin: string) => Promise<void>;
    onProgress?: (received: number, total: number) => void;
    signal?: AbortSignal;
    now?: () => Date;
}

interface PackageOptions {
    build: IndexBuild;
    verify?: (bin: string) => Promise<void>;
    signal?: AbortSignal;
    now?: () => Date;
}

export interface PreparedPackage {
    compat?: string;
    url: string;
    sha256: string;
    obtained: "release" | "source";
}

export interface SourceInstallOptions extends PackageOptions {
    verify: (bin: string) => Promise<void>;
    onProgress?: (message: string) => void;
    onOutput?: (text: string) => void;
}

const stagingPrefix = ".staging-";
const lockPrefix = ".lock-";
const lockTmpPrefix = ".locktmp-";
const lockGuardPrefix = ".lockguard-";
export const lockStaleMs = 10 * 60 * 1000;

function sleep(ms: number): Promise<void> {
    return new Promise((r) => setTimeout(r, ms));
}

interface LockContent {
    pid: number;
    token: string;
}

function parseLockContent(text: string): LockContent | undefined {
    const value = text.trim();
    if (value === "") return undefined;
    const separator = value.indexOf(":");
    const rawPid = separator < 0 ? value : value.slice(0, separator);
    if (!/^\d+$/.test(rawPid)) return undefined;
    return {
        pid: Number(rawPid),
        token: separator < 0 ? "" : value.slice(separator + 1),
    };
}

// Puts a displaced lock back only if the destination is still unclaimed.
async function restoreLockFile(from: string, to: string): Promise<void> {
    let data: Buffer;
    try {
        data = await fsp.readFile(from);
    } catch {
        return;
    }
    try {
        await fsp.writeFile(to, data, { flag: "wx" });
    } catch {
        return;
    }
    await fsp.rm(from, { force: true }).catch(() => {});
}

async function lockFileActive(file: string): Promise<boolean> {
    const st = await fsp.stat(file).catch(() => undefined);
    if (!st) return false;
    const fresh = Date.now() - st.mtimeMs <= lockStaleMs;
    let owner: LockContent | undefined;
    try {
        owner = parseLockContent(await fsp.readFile(file, "utf8"));
    } catch {
        return fresh;
    }
    if (owner === undefined) return fresh;
    return (
        fresh &&
        (owner.pid === process.pid ||
            (owner.pid !== process.pid && pidAlive(owner.pid)))
    );
}

// The only way a build id turns into a path component.
export function buildDirName(build: BuildId): string {
    if (!validCommit(build.commit) || !validCommitTime(build.commitTime)) {
        throw new Error("invalid build identity");
    }
    return display(build);
}

function pidAlive(pid: number): boolean {
    try {
        process.kill(pid, 0);
        return true;
    } catch (err) {
        return (err as NodeJS.ErrnoException).code === "EPERM";
    }
}

export class Store {
    constructor(
        readonly root: string,
        private readonly platform: Platform,
        private readonly compileSource: typeof buildSource = buildSource,
    ) {}

    // Resolves id under the root; throws for anything but a build directory
    // name, so no caller can reach outside the store.
    private child(id: string): string {
        if (!validBuildDir(id)) {
            throw new Error(`invalid build directory name: ${id}`);
        }
        const p = path.join(this.root, id);
        if (path.dirname(p) !== path.normalize(this.root)) {
            throw new Error(`build directory escapes the store: ${id}`);
        }
        return p;
    }

    private async ensureRoot(): Promise<void> {
        await fsp.mkdir(this.root, { recursive: true });
    }

    // Removes a build directory only if it really lives under the store.
    private async removeChild(id: string): Promise<void> {
        const dir = this.child(id);
        const realRoot = await fsp.realpath(this.root);
        let real: string;
        try {
            real = await fsp.realpath(dir);
        } catch {
            return;
        }
        if (path.dirname(real) !== realRoot) {
            throw new Error(`refusing to remove ${dir}: not inside the store`);
        }
        await fsp.rm(dir, { recursive: true, force: true, maxRetries: 3 });
    }

    dirOf(build: BuildId): string {
        return this.child(buildDirName(build));
    }

    binOf(build: BuildId): string {
        return path.join(this.dirOf(build), binaryName(this.platform));
    }

    async list(): Promise<InstalledBuild[]> {
        let names: string[];
        try {
            names = await fsp.readdir(this.root);
        } catch {
            return [];
        }
        const out: InstalledBuild[] = [];
        for (const id of names) {
            if (!validBuildDir(id)) {
                continue;
            }
            const dir = path.join(this.root, id);
            const bin = path.join(dir, binaryName(this.platform));
            try {
                const m = JSON.parse(
                    await fsp.readFile(path.join(dir, "manifest.json"), "utf8"),
                ) as StoredManifest;
                await fsp.access(bin);
                if (display(m) !== id) {
                    continue;
                }
                out.push({
                    id,
                    dir,
                    bin,
                    commit: m.commit,
                    commitTime: m.commitTime,
                    compat: m.compat,
                    lastUsedAt: m.lastUsedAt ?? m.installedAt,
                });
            } catch {}
        }
        return out;
    }

    async find(hash: string): Promise<InstalledBuild | undefined> {
        const hits = (await this.list()).filter((b) =>
            matchesPrefix(b.commit, hash),
        );
        return hits.length === 1 ? hits[0] : undefined;
    }

    async install(opts: InstallOptions): Promise<InstalledBuild> {
        return this.installPackage(opts, (staging, pkg) =>
            prepareArchive(opts, staging, pkg),
        );
    }

    async installSource(opts: SourceInstallOptions): Promise<InstalledBuild> {
        const repository = opts.build.source?.repository;
        if (!repository)
            throw new Error("source build is missing its repository");
        return this.installPackage(opts, async (staging, pkg) => {
            const release = await this.lock(
                "source-build",
                15 * 60_000,
                opts.signal,
            );
            try {
                const result = await this.compileSource({
                    build: opts.build,
                    repository,
                    workDir: path.join(staging, "work"),
                    cacheRoot: path.join(this.root, ".build-cache"),
                    destination: path.join(pkg, binaryName(this.platform)),
                    signal: opts.signal,
                    onProgress: opts.onProgress,
                    onOutput: opts.onOutput,
                });
                return {
                    ...result,
                    url: repository,
                    compat: opts.build.compat,
                    obtained: "source",
                };
            } finally {
                await release();
            }
        });
    }

    private async installPackage(
        opts: PackageOptions,
        prepare: (staging: string, pkg: string) => Promise<PreparedPackage>,
    ): Promise<InstalledBuild> {
        opts.signal?.throwIfAborted();
        const id = buildDirName(opts.build);
        const finalDir = this.child(id);
        await this.ensureRoot();
        const release = await this.lock(id, 15 * 60_000, opts.signal);
        let staging: string | undefined;
        try {
            const have = (await this.list()).find((b) => b.id === id);
            if (have) {
                if (have.commit !== opts.build.commit)
                    throw new Error(
                        `build directory ${id} belongs to a different commit`,
                    );
                try {
                    await opts.verify?.(have.bin);
                    opts.signal?.throwIfAborted();
                    return have;
                } catch {
                    opts.signal?.throwIfAborted();
                }
            }
            staging = path.join(
                this.root,
                `${stagingPrefix}${id}-${randomBytes(4).toString("hex")}-${process.pid}`,
            );
            const pkg = path.join(staging, "pkg");
            await fsp.mkdir(pkg, { recursive: true });
            const prepared = await prepare(staging, pkg);
            opts.signal?.throwIfAborted();
            await opts.verify?.(path.join(pkg, binaryName(this.platform)));
            opts.signal?.throwIfAborted();
            const stamp = (opts.now?.() ?? new Date()).toISOString();
            const stored: StoredManifest = {
                commit: opts.build.commit,
                commitTime: opts.build.commitTime,
                ...prepared,
                os: this.platform.os,
                arch: this.platform.arch,
                installedAt: stamp,
                lastUsedAt: stamp,
            };
            await fsp.writeFile(
                path.join(pkg, "manifest.json"),
                `${JSON.stringify(stored, null, 2)}\n`,
            );
            await publishPackage(pkg, finalDir);
            const done = (await this.list()).find((b) => b.id === id);
            if (!done) throw new Error(`installed ${id} but it is not listed`);
            return done;
        } finally {
            try {
                if (staging)
                    await fsp.rm(staging, { recursive: true, force: true });
            } finally {
                await release();
            }
        }
    }

    private async acquireTakeover(
        id: string,
        deadline: number,
        signal?: AbortSignal,
    ): Promise<() => Promise<void>> {
        const guard = path.join(this.root, `${lockGuardPrefix}${id}`);
        const token = randomBytes(8).toString("hex");
        for (;;) {
            signal?.throwIfAborted();
            try {
                await fsp.writeFile(guard, `${process.pid}:${token}`, {
                    flag: "wx",
                });
                return async () => {
                    try {
                        const current = parseLockContent(
                            await fsp.readFile(guard, "utf8"),
                        );
                        if (current?.token === token) {
                            await fsp.rm(guard, { force: true });
                        }
                    } catch {}
                };
            } catch (err) {
                if ((err as NodeJS.ErrnoException).code !== "EEXIST") {
                    throw err;
                }
            }
            if (Date.now() > deadline) {
                throw new Error(
                    `timed out waiting for another install of ${id}`,
                );
            }
            try {
                const st = await fsp.stat(guard);
                const owner = parseLockContent(
                    await fsp.readFile(guard, "utf8"),
                );
                const dead =
                    owner !== undefined &&
                    owner.pid !== process.pid &&
                    !pidAlive(owner.pid);
                if (dead || Date.now() - st.mtimeMs > lockStaleMs) {
                    await fsp.rm(guard, { force: true });
                }
            } catch (err) {
                if ((err as NodeJS.ErrnoException).code === "ENOENT") {
                    continue;
                }
            }
            await sleep(25);
        }
    }

    private async releaseOwnedLock(
        id: string,
        token: string,
    ): Promise<void> {
        const file = path.join(this.root, `${lockPrefix}${id}`);
        let releaseTakeover: (() => Promise<void>) | undefined;
        try {
            releaseTakeover = await this.acquireTakeover(
                id,
                Date.now() + 5000,
            );
        } catch {
            return;
        }
        try {
            let current: LockContent | undefined;
            try {
                current = parseLockContent(await fsp.readFile(file, "utf8"));
            } catch {
                return;
            }
            if (current?.token !== token) return;
            const trash = path.join(
                this.root,
                `${lockTmpPrefix}${process.pid}-${randomBytes(6).toString("hex")}`,
            );
            try {
                await fsp.rename(file, trash);
            } catch {
                return;
            }
            let moved: LockContent | undefined;
            try {
                moved = parseLockContent(await fsp.readFile(trash, "utf8"));
            } catch {
                await restoreLockFile(trash, file);
                return;
            }
            if (moved?.token === token) {
                await fsp.rm(trash, { force: true }).catch(() => {});
            } else {
                await restoreLockFile(trash, file);
            }
        } finally {
            await releaseTakeover?.();
        }
    }

    // O_EXCL lock file per build holding the owner's pid and a unique token.
    // Stale takeover and release serialize under a short exclusive guard so
    // waiters never steal a fresh owner's lock.
    private async lock(
        id: string,
        waitMs = 120_000,
        signal?: AbortSignal,
    ): Promise<() => Promise<void>> {
        const file = path.join(this.root, `${lockPrefix}${id}`);
        const deadline = Date.now() + waitMs;
        const token = randomBytes(8).toString("hex");
        const acquire = async (): Promise<() => Promise<void>> => {
            await fsp.writeFile(file, `${process.pid}:${token}`, {
                flag: "wx",
            });
            const beat = setInterval(() => {
                void (async () => {
                    try {
                        const current = parseLockContent(
                            await fsp.readFile(file, "utf8"),
                        );
                        if (current?.token !== token) return;
                        const now = new Date();
                        await fsp.utimes(file, now, now);
                    } catch {}
                })();
            }, lockStaleMs / 4);
            return async () => {
                clearInterval(beat);
                await this.releaseOwnedLock(id, token);
            };
        };
        for (;;) {
            signal?.throwIfAborted();
            try {
                return await acquire();
            } catch (err) {
                if ((err as NodeJS.ErrnoException).code !== "EEXIST") {
                    throw err;
                }
            }
            if (Date.now() > deadline) {
                throw new Error(
                    `timed out waiting for another install of ${id}`,
                );
            }
            let stale = false;
            try {
                const st = await fsp.stat(file);
                const owner = parseLockContent(
                    await fsp.readFile(file, "utf8"),
                );
                const dead =
                    owner !== undefined &&
                    owner.pid !== process.pid &&
                    !pidAlive(owner.pid);
                stale = dead || Date.now() - st.mtimeMs > lockStaleMs;
            } catch (err) {
                if ((err as NodeJS.ErrnoException).code === "ENOENT") {
                    continue;
                }
            }
            if (stale) {
                let releaseTakeover: (() => Promise<void>) | undefined;
                let acquired: (() => Promise<void>) | undefined;
                try {
                    releaseTakeover = await this.acquireTakeover(
                        id,
                        deadline,
                        signal,
                    );
                    let staleNow = false;
                    let missing = false;
                    try {
                        const st = await fsp.stat(file);
                        const owner = parseLockContent(
                            await fsp.readFile(file, "utf8"),
                        );
                        const dead =
                            owner !== undefined &&
                            owner.pid !== process.pid &&
                            !pidAlive(owner.pid);
                        staleNow = dead || Date.now() - st.mtimeMs > lockStaleMs;
                    } catch (err) {
                        if ((err as NodeJS.ErrnoException).code === "ENOENT") {
                            missing = true;
                        }
                    }
                    let canAcquire = missing;
                    if (staleNow) {
                        const snapshot = path.join(
                            this.root,
                            `${lockTmpPrefix}${process.pid}-${randomBytes(6).toString("hex")}`,
                        );
                        let renamed = false;
                        try {
                            await fsp.rename(file, snapshot);
                            renamed = true;
                        } catch (err) {
                            if (
                                (err as NodeJS.ErrnoException).code ===
                                "ENOENT"
                            ) {
                                canAcquire = true;
                            }
                        }
                        if (renamed) {
                            try {
                                const movedSt = await fsp.stat(snapshot);
                                const moved = parseLockContent(
                                    await fsp.readFile(snapshot, "utf8"),
                                );
                                const movedDead =
                                    moved !== undefined &&
                                    moved.pid !== process.pid &&
                                    !pidAlive(moved.pid);
                                const movedStale =
                                    Date.now() - movedSt.mtimeMs > lockStaleMs;
                                if (movedDead || movedStale) {
                                    await fsp.rm(snapshot, { force: true });
                                    canAcquire = true;
                                } else {
                                    await restoreLockFile(snapshot, file);
                                }
                            } catch {
                                await restoreLockFile(snapshot, file);
                            }
                        }
                    }
                    if (canAcquire) {
                        try {
                            acquired = await acquire();
                        } catch (err) {
                            if (
                                (err as NodeJS.ErrnoException).code !==
                                "EEXIST"
                            ) {
                                throw err;
                            }
                        }
                    }
                } finally {
                    await releaseTakeover?.();
                }
                if (acquired) return acquired;
            }
            if (Date.now() > deadline) {
                throw new Error(
                    `timed out waiting for another install of ${id}`,
                );
            }
            await sleep(200);
        }
    }

    async uninstall(id: string): Promise<boolean> {
        if (!validBuildDir(id)) {
            return false;
        }
        const dir = this.child(id);
        if (!(await exists(dir))) {
            return false;
        }
        await this.removeChild(id);
        return true;
    }

    async touch(build: BuildId, now: Date = new Date()): Promise<void> {
        const file = path.join(this.dirOf(build), "manifest.json");
        try {
            const m = JSON.parse(await fsp.readFile(file, "utf8"));
            m.lastUsedAt = now.toISOString();
            await fsp.writeFile(file, `${JSON.stringify(m, null, 2)}\n`);
        } catch {}
    }

    // Removes the least recently used builds beyond max; builds listed in
    // keep are never removed and do not count toward the limit.
    async prune(
        keep: ReadonlySet<string>,
        max = maxInstalled,
    ): Promise<string[]> {
        const all = await this.list();
        const others = all
            .filter((b) => !keep.has(b.id))
            .sort((a, b) => b.lastUsedAt.localeCompare(a.lastUsedAt));
        const room = Math.max(
            0,
            max - all.filter((b) => keep.has(b.id)).length,
        );
        const removed: string[] = [];
        for (const b of others.slice(room)) {
            try {
                await this.removeChild(b.id);
                removed.push(b.id);
            } catch {
                // In use by another window (Windows) or not removable: keep it.
            }
        }
        return removed;
    }

    async cleanStaging(): Promise<void> {
        let names: string[];
        try {
            names = await fsp.readdir(this.root);
        } catch {
            return;
        }
        const errors: unknown[] = [];
        for (const n of names) {
            try {
                if (n.startsWith(lockGuardPrefix)) {
                    const file = path.join(this.root, n);
                    const st = await fsp.stat(file).catch(() => undefined);
                    if (!st) continue;
                    let owner: LockContent | undefined;
                    try {
                        owner = parseLockContent(
                            await fsp.readFile(file, "utf8"),
                        );
                    } catch {
                        owner = undefined;
                    }
                    const dead =
                        owner !== undefined &&
                        owner.pid !== process.pid &&
                        !pidAlive(owner.pid);
                    if (dead || Date.now() - st.mtimeMs > lockStaleMs) {
                        await fsp.rm(file, { force: true });
                    }
                    continue;
                }
                if (n.startsWith(lockPrefix)) {
                    const file = path.join(this.root, n);
                    const st = await fsp.stat(file).catch(() => undefined);
                    if (st && Date.now() - st.mtimeMs > lockStaleMs) {
                        await fsp.rm(file, { force: true });
                    }
                    continue;
                }
                if (n.startsWith(lockTmpPrefix)) {
                    const pid = Number.parseInt(
                        n.slice(lockTmpPrefix.length),
                        10,
                    );
                    if (
                        pid !== process.pid &&
                        Number.isFinite(pid) &&
                        pidAlive(pid)
                    ) {
                        continue;
                    }
                    await fsp.rm(path.join(this.root, n), { force: true });
                    continue;
                }
                if (n.startsWith(recoveryPrefix)) {
                    const match = /^\.recovery-(.+)-[0-9a-f]{8}$/.exec(n);
                    const targetName = match?.[1];
                    if (!targetName || !validBuildDir(targetName)) {
                        continue;
                    }
                    const targetLock = path.join(
                        this.root,
                        `${lockPrefix}${targetName}`,
                    );
                    if (await lockFileActive(targetLock)) {
                        continue;
                    }
                    const target = this.child(targetName);
                    const recovery = path.join(this.root, n);
                    let targetExists = true;
                    try {
                        await fsp.lstat(target);
                    } catch (err) {
                        if ((err as NodeJS.ErrnoException).code !== "ENOENT") {
                            throw err;
                        }
                        targetExists = false;
                    }
                    if (!targetExists) {
                        try {
                            await fsp.rename(recovery, target);
                        } catch (err) {
                            let nowExists = true;
                            try {
                                await fsp.lstat(target);
                            } catch (check) {
                                if (
                                    (check as NodeJS.ErrnoException).code ===
                                    "ENOENT"
                                ) {
                                    nowExists = false;
                                }
                            }
                            if (!nowExists) throw err;
                            await fsp.rm(recovery, {
                                recursive: true,
                                force: true,
                            });
                        }
                    } else {
                        await fsp.rm(recovery, {
                            recursive: true,
                            force: true,
                        });
                    }
                    continue;
                }
                if (!n.startsWith(stagingPrefix)) {
                    continue;
                }
                const pid = Number.parseInt(
                    n.slice(n.lastIndexOf("-") + 1),
                    10,
                );
                if (
                    pid !== process.pid &&
                    Number.isFinite(pid) &&
                    pidAlive(pid)
                ) {
                    continue;
                }
                await fsp.rm(path.join(this.root, n), {
                    recursive: true,
                    force: true,
                });
            } catch (err) {
                errors.push(err);
            }
        }
        if (errors.length > 0) {
            throw new Error(
                `failed to clean toolchain store: ${errors.map(String).join("; ")}`,
                { cause: errors[0] },
            );
        }
    }
}

async function exists(p: string): Promise<boolean> {
    try {
        await fsp.access(p);
        return true;
    } catch {
        return false;
    }
}
