import { createHash } from "node:crypto";
import {
    type BuildId,
    compare,
    newestFirst,
    resolveAbbrev,
    validCommit,
    validCommitTime,
} from "./buildid";
import { satisfiesCompat } from "./compat";
import { checkUrl, type Get, readCapped } from "./net";
import type { Platform } from "./platform";

export const defaultIndexUrl =
    "https://github.com/kigumi-dev/kigumi/releases/download/index/index.json";

export const maxIndexBytes = 1 << 20;
export const maxArchiveBytes = 512 << 20;
const manifestFormat = 2;

export type Channel = "builds" | "releases";

export interface IndexBuild extends BuildId {
    compat?: string;
    tag?: string;
    source?: { repository: string };
    manifestUrl?: string;
    manifestSha256?: string;
    // Entries are "<os>_<arch>"; undefined means the index does not say.
    platforms?: string[];
}

export interface Index {
    builds: IndexBuild[];
}

export interface ManifestAsset {
    name: string;
    sha256: string;
    size: number;
    // Size of the kigumi binary once unpacked; bounds the expansion.
    unpackedSize: number;
    url?: string;
}

export interface Manifest extends BuildId {
    compat?: string;
    tag?: string;
    assets: ManifestAsset[];
}

function obj(v: unknown, what: string): Record<string, unknown> {
    if (typeof v !== "object" || v === null || Array.isArray(v)) {
        throw new Error(`${what}: not an object`);
    }
    return v as Record<string, unknown>;
}

function str(o: Record<string, unknown>, key: string, what: string): string {
    const v = o[key];
    if (typeof v !== "string" || v === "") {
        throw new Error(`${what}: missing ${key}`);
    }
    return v;
}

function optStr(o: Record<string, unknown>, key: string): string | undefined {
    const v = o[key];
    return typeof v === "string" && v !== "" ? v : undefined;
}

function commitOf(o: Record<string, unknown>, what: string): string {
    const c = str(o, "commit", what).toLowerCase();
    if (!validCommit(c)) {
        throw new Error(`${what}: commit must be 40 hex digits`);
    }
    return c;
}

function timeOf(o: Record<string, unknown>, what: string): string {
    const t = str(o, "commitTime", what);
    if (!validCommitTime(t)) {
        throw new Error(`${what}: commitTime must be RFC 3339`);
    }
    return t;
}

function sha256Of(
    o: Record<string, unknown>,
    key: string,
    what: string,
): string {
    const v = str(o, key, what).toLowerCase();
    if (!/^[0-9a-f]{64}$/.test(v)) {
        throw new Error(`${what}: ${key} must be 64 hex digits`);
    }
    return v;
}

function parseJson(text: string, what: string): Record<string, unknown> {
    let v: unknown;
    try {
        v = JSON.parse(text);
    } catch (err) {
        throw new Error(`${what}: invalid JSON (${err})`);
    }
    return obj(v, what);
}

function normPlatform(v: unknown): string | undefined {
    if (typeof v === "string") {
        return v.replace("/", "_");
    }
    if (typeof v === "object" && v !== null) {
        const o = v as Record<string, unknown>;
        if (typeof o.os === "string" && typeof o.arch === "string") {
            return `${o.os}_${o.arch}`;
        }
    }
    return undefined;
}

export function parseIndex(text: string): Index {
    const root = parseJson(text, "index");
    if (root.formatVersion !== 1 && root.formatVersion !== 2) {
        throw new Error(
            `index: unsupported formatVersion ${JSON.stringify(root.formatVersion)}`,
        );
    }
    if (!Array.isArray(root.builds)) {
        throw new Error("index: missing builds");
    }
    const builds = root.builds.map((raw, i): IndexBuild => {
        const what = `index.builds[${i}]`;
        const o = obj(raw, what);
        const platforms = Array.isArray(o.platforms)
            ? o.platforms
                  .map(normPlatform)
                  .filter((p): p is string => p !== undefined)
            : undefined;
        const identity = {
            commit: commitOf(o, what),
            commitTime: timeOf(o, what),
            compat: optStr(o, "compat"),
            tag: optStr(o, "tag"),
        };
        if (o.source !== undefined) {
            if (root.formatVersion !== 2) {
                throw new Error(
                    `${what}: source builds require index formatVersion 2`,
                );
            }
            if (
                o.manifestUrl !== undefined ||
                o.manifestSha256 !== undefined ||
                o.platforms !== undefined ||
                o.tag !== undefined
            ) {
                throw new Error(
                    `${what}: source and binary release metadata cannot be mixed`,
                );
            }
            const source = obj(o.source, `${what}.source`);
            const compat = str(o, "compat", what);
            if (!/^[0-9]+\.[0-9]+$/.test(compat)) {
                throw new Error(`${what}: source compat must be major.minor`);
            }
            const repository = checkUrl(str(source, "repository", what));
            if (
                repository.username ||
                repository.password ||
                repository.hash ||
                repository.search
            ) {
                throw new Error(
                    `${what}: repository URL must not contain credentials, a query or a fragment`,
                );
            }
            return {
                ...identity,
                compat,
                source: { repository: repository.toString() },
            };
        }
        return {
            ...identity,
            manifestUrl: checkUrl(str(o, "manifestUrl", what), true).toString(),
            manifestSha256: sha256Of(o, "manifestSha256", what),
            platforms,
        };
    });
    if (new Set(builds.map((b) => b.commit)).size !== builds.length) {
        throw new Error("index: duplicate commit");
    }
    return { builds: newestFirst(builds) };
}

export function parseManifest(text: string): Manifest {
    const root = parseJson(text, "manifest");
    if (root.formatVersion !== manifestFormat) {
        throw new Error(
            `manifest: unsupported formatVersion ${JSON.stringify(root.formatVersion)}`,
        );
    }
    if (!Array.isArray(root.assets)) {
        throw new Error("manifest: missing assets");
    }
    const assets = root.assets.map((raw, i): ManifestAsset => {
        const what = `manifest.assets[${i}]`;
        const o = obj(raw, what);
        const size = o.size;
        if (
            typeof size !== "number" ||
            !Number.isInteger(size) ||
            size <= 0 ||
            size > maxArchiveBytes
        ) {
            throw new Error(
                `${what}: size must be between 1 and ${maxArchiveBytes}`,
            );
        }
        const name = str(o, "name", what);
        if (name.includes("/") || name.includes("\\") || name.startsWith(".")) {
            throw new Error(`${what}: unsafe asset name`);
        }
        const url = optStr(o, "url");
        if (url) {
            checkUrl(url, true);
        }
        const unpacked = o.unpackedSize;
        if (
            typeof unpacked !== "number" ||
            !Number.isInteger(unpacked) ||
            unpacked <= 0 ||
            unpacked > maxArchiveBytes
        ) {
            throw new Error(`${what}: unpackedSize is required`);
        }
        return {
            name,
            sha256: sha256Of(o, "sha256", what),
            size,
            unpackedSize: unpacked,
            url,
        };
    });
    return {
        commit: commitOf(root, "manifest"),
        commitTime: timeOf(root, "manifest"),
        compat: optStr(root, "compat"),
        tag: optStr(root, "tag"),
        assets,
    };
}

export function supportsPlatform(b: IndexBuild, p: Platform): boolean {
    return (
        b.platforms === undefined || b.platforms.includes(`${p.os}_${p.arch}`)
    );
}

export function filterChannel(
    builds: readonly IndexBuild[],
    channel: Channel,
): IndexBuild[] {
    return channel === "releases" ? builds.filter((b) => b.tag) : [...builds];
}

export interface Pick {
    build?: IndexBuild;
    // The newest build for this channel and platform exists but its compat
    // does not meet the workspace minimum.
    headIncompatible: boolean;
}

export function pickLatest(
    index: Index,
    opts: { channel: Channel; compat?: string; platform: Platform },
): Pick {
    const usable = newestFirst(
        filterChannel(index.builds, opts.channel).filter((b) =>
            supportsPlatform(b, opts.platform),
        ),
    );
    if (usable.length === 0) {
        return { headIncompatible: false };
    }
    if (!opts.compat) {
        return { build: usable[0], headIncompatible: false };
    }
    const hit = usable.find((b) => satisfiesCompat(b.compat, opts.compat));
    return {
        build: hit,
        headIncompatible: !satisfiesCompat(usable[0].compat, opts.compat),
    };
}

export type PinPick =
    | { kind: "found"; build: IndexBuild }
    | { kind: "none" }
    | { kind: "invalid" }
    | { kind: "ambiguous"; candidates: IndexBuild[] };

export function pickPin(index: Index, hash: string): PinPick {
    return resolveAbbrev(index.builds, hash);
}

// A head older than the last one seen is a rollback, not an update.
export function isRollback(
    head: BuildId | undefined,
    lastSeen: BuildId | undefined,
): boolean {
    return head !== undefined && lastSeen !== undefined
        ? compare(head, lastSeen) < 0
        : false;
}

export interface IndexCache {
    etag?: string;
    body: string;
}

export interface LoadedIndex {
    index: Index;
    cache: IndexCache;
    stale: boolean;
}

export async function loadIndex(
    url: string,
    cache: IndexCache | undefined,
    get: Get,
    signal?: AbortSignal,
): Promise<LoadedIndex> {
    const fromCache = (): LoadedIndex | undefined =>
        cache
            ? { index: parseIndex(cache.body), cache, stale: true }
            : undefined;
    let res: Awaited<ReturnType<Get>>;
    try {
        const headers: Record<string, string> = {};
        if (cache?.etag) {
            headers["If-None-Match"] = cache.etag;
        }
        res = await get(url, { headers, signal });
    } catch (err) {
        const c = fromCache();
        if (c) {
            return c;
        }
        throw new Error(`could not fetch ${url}: ${err}`, { cause: err });
    }
    if (res.status === 304 && cache) {
        res.body.destroy();
        return { index: parseIndex(cache.body), cache, stale: false };
    }
    if (res.status < 200 || res.status >= 300) {
        res.body.destroy();
        const c = fromCache();
        if (c) {
            return c;
        }
        throw new Error(`could not fetch ${url}: HTTP ${res.status}`);
    }
    const body = (await readCapped(res, maxIndexBytes)).toString("utf8");
    const index = parseIndex(body);
    const etag = res.headers.etag;
    return {
        index,
        cache: { etag: typeof etag === "string" ? etag : undefined, body },
        stale: false,
    };
}

export async function loadManifest(
    build: IndexBuild,
    get: Get,
    signal?: AbortSignal,
): Promise<Manifest> {
    if (build.source || !build.manifestUrl || !build.manifestSha256) {
        throw new Error("source builds do not have a binary release manifest");
    }
    const res = await get(build.manifestUrl, { signal });
    if (res.status !== 200) {
        res.body.destroy();
        throw new Error(
            `could not fetch ${build.manifestUrl}: HTTP ${res.status}`,
        );
    }
    const bytes = await readCapped(res, maxIndexBytes);
    const got = createHash("sha256").update(bytes).digest("hex");
    if (got !== build.manifestSha256) {
        throw new Error(`manifest checksum mismatch for ${build.commit}`);
    }
    const manifest = parseManifest(bytes.toString("utf8"));
    if (manifest.commit !== build.commit) {
        throw new Error(
            `manifest is for ${manifest.commit}, index says ${build.commit}`,
        );
    }
    return manifest;
}

export function assetUrl(build: IndexBuild, asset: ManifestAsset): string {
    if (!build.manifestUrl) {
        throw new Error("binary release is missing its manifest URL");
    }
    return asset.url ?? new URL(asset.name, build.manifestUrl).toString();
}
