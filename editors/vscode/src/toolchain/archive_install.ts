import { createHash } from "node:crypto";
import * as fs from "node:fs";
import * as fsp from "node:fs/promises";
import * as path from "node:path";
import { pipeline } from "node:stream/promises";
import { assetUrl, maxArchiveBytes } from "./index";
import { archiveDeadlineMs, type Get } from "./net";
import { assetName, binaryName } from "./platform";
import type { InstallOptions, PreparedPackage } from "./store";
import { extractTarGz } from "./tar";

const allowedEntry =
    /^([^/]+\/)?(kigumi(\.exe)?|LICENSE(\.txt|\.md)?|README(\.md|\.txt)?)$/;

export async function prepareArchive(
    opts: InstallOptions,
    staging: string,
    pkg: string,
): Promise<PreparedPackage> {
    const { build, manifest, platform, get } = opts;
    const name = assetName(build, platform);
    const asset = manifest.assets.find((a) => a.name === name);
    if (!asset)
        throw new Error(`build has no ${platform.os}/${platform.arch} asset`);
    const url = assetUrl(build, asset);
    const archive = path.join(staging, "archive.tar.gz");
    await download(url, archive, asset, get, opts);
    opts.signal?.throwIfAborted();
    const unpacked = path.join(staging, "unpacked");
    const binName = binaryName(platform);
    const { files } = await extractTarGz(archive, unpacked, {
        maxTotal: Math.floor(asset.unpackedSize * 1.25) + (1 << 20),
        allow: (n, isDir) => (isDir ? !n.includes("/") : allowedEntry.test(n)),
    });
    const rel = files.find(
        (f) => path.posix.basename(f) === binName && f.split("/").length <= 2,
    );
    if (!rel) throw new Error(`${name} does not contain ${binName}`);
    const bin = path.join(pkg, binName);
    await fsp.rename(path.join(unpacked, ...rel.split("/")), bin);
    await fsp.chmod(bin, 0o755);
    return {
        compat: manifest.compat ?? build.compat,
        url,
        sha256: asset.sha256,
        obtained: "release",
    };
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
