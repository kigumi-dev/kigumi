import { createHash, randomBytes } from "node:crypto";
import * as fs from "node:fs";
import * as fsp from "node:fs/promises";
import * as path from "node:path";
import { pipeline } from "node:stream/promises";
import {
    type BuildId,
    display,
    matchesPrefix,
    validBuildDir,
    validCommit,
    validCommitTime,
} from "./buildid";
import {
    assetUrl,
    type IndexBuild,
    type Manifest,
    maxArchiveBytes,
} from "./index";
import { archiveDeadlineMs, type Get } from "./net";
import { assetName, binaryName, type Platform } from "./platform";
import { extractTarGz } from "./tar";

export const maxInstalled = 5;

export interface StoredManifest extends BuildId {
    compat?: string;
    os: string;
    arch: string;
    url: string;
    sha256: string;
    installedAt: string;
    lastUsedAt: string;
    obtained: "release";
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

const stagingPrefix = ".staging-";
const lockPrefix = ".lock-";
export const lockStaleMs = 10 * 60 * 1000;

const allowedEntry =
    /^([^/]+\/)?(kigumi(\.exe)?|LICENSE(\.txt|\.md)?|README(\.md|\.txt)?)$/;

function sleep(ms: number): Promise<void> {
    return new Promise((r) => setTimeout(r, ms));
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
        const id = buildDirName(opts.build);
        const finalDir = this.child(id);
        await this.ensureRoot();
        const release = await this.lock(id);
        try {
            return await this.installLocked(opts, id, finalDir);
        } finally {
            await release();
        }
    }

    private async installLocked(
        opts: InstallOptions,
        id: string,
        finalDir: string,
    ): Promise<InstalledBuild> {
        const { build, manifest, platform, get } = opts;
        const now = opts.now ?? (() => new Date());
        if (await exists(finalDir)) {
            const have = (await this.list()).find((b) => b.id === id);
            if (have) {
                try {
                    await opts.verify?.(have.bin);
                    return have;
                } catch {}
            }
            await this.removeChild(id);
        }
        const name = assetName(build, platform);
        const asset = manifest.assets.find((a) => a.name === name);
        if (!asset) {
            throw new Error(
                `build ${id} has no ${platform.os}/${platform.arch} asset`,
            );
        }
        const url = assetUrl(build, asset);
        const staging = path.join(
            this.root,
            `${stagingPrefix}${id}-${randomBytes(4).toString("hex")}-${process.pid}`,
        );
        await fsp.mkdir(staging);
        try {
            const archive = path.join(staging, "archive.tar.gz");
            await download(url, archive, asset, get, opts);
            const unpacked = path.join(staging, "unpacked");
            const binName = binaryName(platform);
            const { files } = await extractTarGz(archive, unpacked, {
                maxTotal: Math.floor(asset.unpackedSize * 1.25) + (1 << 20),
                allow: (n, isDir) =>
                    isDir ? !n.includes("/") : allowedEntry.test(n),
            });
            const rel = files.find(
                (f) =>
                    path.posix.basename(f) === binName &&
                    f.split("/").length <= 2,
            );
            if (!rel) {
                throw new Error(`${name} does not contain ${binName}`);
            }
            const pkg = path.join(staging, "pkg");
            await fsp.mkdir(pkg);
            const bin = path.join(pkg, binName);
            await fsp.rename(path.join(unpacked, ...rel.split("/")), bin);
            await fsp.chmod(bin, 0o755);
            const stamp = now().toISOString();
            const stored: StoredManifest = {
                commit: build.commit,
                commitTime: build.commitTime,
                compat: manifest.compat ?? build.compat,
                os: platform.os,
                arch: platform.arch,
                url,
                sha256: asset.sha256,
                installedAt: stamp,
                lastUsedAt: stamp,
                obtained: "release",
            };
            await fsp.writeFile(
                path.join(pkg, "manifest.json"),
                `${JSON.stringify(stored, null, 2)}\n`,
            );
            await opts.verify?.(bin);
            try {
                await fsp.rename(pkg, finalDir);
            } catch (err) {
                const code = (err as NodeJS.ErrnoException).code;
                if (
                    code !== "ENOTEMPTY" &&
                    code !== "EEXIST" &&
                    code !== "EPERM"
                ) {
                    throw err;
                }
            }
        } finally {
            await fsp.rm(staging, { recursive: true, force: true });
        }
        const done = (await this.list()).find((b) => b.id === id);
        if (!done) {
            throw new Error(`installed ${id} but it is not listed`);
        }
        return done;
    }

    // O_EXCL lock file per build holding the owner's pid. A lock whose owner
    // is gone, or that nobody refreshed for lockStaleMs, is taken over.
    private async lock(
        id: string,
        waitMs = 120_000,
    ): Promise<() => Promise<void>> {
        const file = path.join(this.root, `${lockPrefix}${id}`);
        const deadline = Date.now() + waitMs;
        for (;;) {
            try {
                await fsp.writeFile(file, String(process.pid), { flag: "wx" });
                const beat = setInterval(() => {
                    const now = new Date();
                    fsp.utimes(file, now, now).catch(() => {});
                }, lockStaleMs / 4);
                return async () => {
                    clearInterval(beat);
                    await fsp.rm(file, { force: true });
                };
            } catch (err) {
                if ((err as NodeJS.ErrnoException).code !== "EEXIST") {
                    throw err;
                }
            }
            try {
                const st = await fsp.stat(file);
                const owner = Number.parseInt(
                    await fsp.readFile(file, "utf8").catch(() => ""),
                    10,
                );
                const dead =
                    Number.isFinite(owner) &&
                    owner !== process.pid &&
                    !pidAlive(owner);
                if (dead || Date.now() - st.mtimeMs > lockStaleMs) {
                    await fsp.rm(file, { force: true });
                    continue;
                }
            } catch {
                continue;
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
        for (const n of names) {
            if (n.startsWith(lockPrefix)) {
                const file = path.join(this.root, n);
                const st = await fsp.stat(file).catch(() => undefined);
                if (st && Date.now() - st.mtimeMs > lockStaleMs) {
                    await fsp.rm(file, { force: true });
                }
                continue;
            }
            if (!n.startsWith(stagingPrefix)) {
                continue;
            }
            const pid = Number.parseInt(n.slice(n.lastIndexOf("-") + 1), 10);
            if (pid !== process.pid && Number.isFinite(pid) && pidAlive(pid)) {
                continue;
            }
            await fsp.rm(path.join(this.root, n), {
                recursive: true,
                force: true,
            });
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

async function download(
    url: string,
    dest: string,
    asset: { sha256: string; size: number },
    get: Get,
    opts: InstallOptions,
): Promise<void> {
    if (asset.size > maxArchiveBytes) {
        throw new Error(`${url}: archive is too large`);
    }
    const res = await get(url, {
        signal: opts.signal,
        deadlineMs: archiveDeadlineMs,
    });
    if (res.status !== 200) {
        res.body.destroy();
        throw new Error(`could not download ${url}: HTTP ${res.status}`);
    }
    const hash = createHash("sha256");
    let received = 0;
    const out = fs.createWriteStream(dest);
    try {
        await pipeline(
            res.body,
            async function* (src: AsyncIterable<Buffer>) {
                for await (const chunk of src) {
                    received += chunk.length;
                    if (received > asset.size) {
                        throw new Error(
                            `${url}: body is larger than the expected ${asset.size} bytes`,
                        );
                    }
                    hash.update(chunk);
                    opts.onProgress?.(received, asset.size);
                    yield chunk;
                }
            },
            out,
        );
    } finally {
        res.body.destroy();
    }
    if (received !== asset.size) {
        throw new Error(
            `${url}: expected ${asset.size} bytes, got ${received}`,
        );
    }
    const got = hash.digest("hex");
    if (got !== asset.sha256.toLowerCase()) {
        throw new Error(`${url}: sha256 mismatch (got ${got})`);
    }
}
