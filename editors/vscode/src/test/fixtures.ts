import { createHash } from "node:crypto";
import * as http from "node:http";
import type { AddressInfo } from "node:net";
import * as zlib from "node:zlib";
import { makeGet } from "../toolchain/net";
import { assetName, type Platform } from "../toolchain/platform";

export interface TarEntry {
    name: string;
    data?: string;
    type?: string;
    mode?: number;
    sizeField?: string;
}

function octalField(n: number, width: number): string {
    return `${n.toString(8).padStart(width - 1, "0")}\0`;
}

function header(e: TarEntry, size: number): Buffer {
    const h = Buffer.alloc(512);
    h.write(e.name, 0, 100, "utf8");
    h.write(octalField(e.mode ?? 0o644, 8), 100);
    h.write(octalField(0, 8), 108);
    h.write(octalField(0, 8), 116);
    h.write(e.sizeField ?? octalField(size, 12), 124);
    h.write(octalField(0, 12), 136);
    h.write("        ", 148);
    h.write(e.type ?? "0", 156);
    h.write("ustar\0", 257);
    h.write("00", 263);
    let sum = 0;
    for (const b of h) {
        sum += b;
    }
    h.write(`${sum.toString(8).padStart(6, "0")}\0 `, 148);
    return h;
}

export function makeTar(entries: TarEntry[], end = true): Buffer {
    const parts: Buffer[] = [];
    for (const e of entries) {
        const body = Buffer.from(e.data ?? "");
        parts.push(header(e, body.length));
        if (body.length > 0) {
            parts.push(body, Buffer.alloc((512 - (body.length % 512)) % 512));
        }
    }
    if (end) {
        parts.push(Buffer.alloc(1024));
    }
    return Buffer.concat(parts);
}

export function makeTarGz(entries: TarEntry[]): Buffer {
    return zlib.gzipSync(makeTar(entries));
}

export const sha256 = (b: Buffer | string): string =>
    createHash("sha256").update(b).digest("hex");

export interface FakeBuild {
    commit: string;
    commitTime: string;
    compat?: string;
    tag?: string;
    // Contents of the kigumi binary inside the archive.
    script?: string;
    corruptSha?: boolean;
    extraEntries?: TarEntry[];
    // Declared unpacked size of the binary (defaults to its real size).
    unpackedSize?: number;
    // Serve more bytes than the manifest declares.
    oversize?: boolean;
}

export interface FakeServer {
    base: string;
    hits: string[];
    index(builds: FakeBuild[], platform: Platform): string;
    setBuilds(builds: FakeBuild[], platform: Platform): void;
    close(): Promise<void>;
}

export function fakeBinary(commit: string): string {
    return `#!/bin/sh\nif [ "$1" = version ]; then echo '{"commit":"${commit}","dirty":false}'; fi\n`;
}

export async function startServer(
    builds: FakeBuild[],
    platform: Platform,
): Promise<FakeServer> {
    const files = new Map<string, { body: Buffer; type: string }>();
    const hits: string[] = [];
    let etagCounter = 0;
    let base = "";
    const server = http.createServer((req, res) => {
        hits.push(`${req.method} ${req.url}`);
        const f = files.get(req.url ?? "");
        if (!f) {
            res.statusCode = 404;
            res.end();
            return;
        }
        const etag = `"${etagCounter}"`;
        if (req.url === "/index.json") {
            if (req.headers["if-none-match"] === etag) {
                res.statusCode = 304;
                res.end();
                return;
            }
            res.setHeader("ETag", etag);
        }
        res.setHeader("Content-Type", f.type);
        res.end(f.body);
    });
    await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
    base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;

    const set = (bs: FakeBuild[], p: Platform) => {
        files.clear();
        etagCounter++;
        const idx = bs.map((b) => {
            const stamp = `${b.commitTime.slice(0, 10).replaceAll("-", "")}-${b.commit.slice(0, 12)}`;
            const name = `kigumi_${stamp}_${p.os}_${p.arch}.tar.gz`;
            const archive = makeTarGz([
                { name: "LICENSE", data: "MIT" },
                {
                    name: p.os === "windows" ? "kigumi.exe" : "kigumi",
                    data: b.script ?? fakeBinary(b.commit),
                    mode: 0o755,
                },
                ...(b.extraEntries ?? []),
            ]);
            files.set(`/${stamp}/${name}`, {
                body: b.oversize
                    ? Buffer.concat([archive, Buffer.alloc(5_000_000)])
                    : archive,
                type: "application/gzip",
            });
            const manifest = Buffer.from(
                JSON.stringify({
                    formatVersion: 2,
                    commit: b.commit,
                    commitTime: b.commitTime,
                    compat: b.compat,
                    tag: b.tag,
                    assets: [
                        {
                            name,
                            sha256: b.corruptSha
                                ? "0".repeat(64)
                                : sha256(archive),
                            size: archive.length,
                            unpackedSize:
                                b.unpackedSize ??
                                (b.script ?? fakeBinary(b.commit)).length,
                        },
                    ],
                }),
            );
            files.set(`/${stamp}/release-manifest.json`, {
                body: manifest,
                type: "application/json",
            });
            return {
                commit: b.commit,
                commitTime: b.commitTime,
                compat: b.compat,
                tag: b.tag,
                manifestUrl: `${base}/${stamp}/release-manifest.json`,
                manifestSha256: sha256(manifest),
                platforms: [`${p.os}_${p.arch}`],
            };
        });
        files.set("/index.json", {
            body: Buffer.from(
                JSON.stringify({ formatVersion: 1, builds: idx }),
            ),
            type: "application/json",
        });
    };
    set(builds, platform);
    return {
        base,
        hits,
        index: () => `${base}/index.json`,
        setBuilds: set,
        close: () =>
            new Promise<void>((r) => {
                server.closeAllConnections();
                server.close(() => r());
            }),
    };
}

export { assetName };

export const h = (prefix: string): string => prefix.padEnd(40, "0");

export const testGet = makeGet({ allowInsecure: true });
