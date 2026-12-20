import * as fs from "node:fs";
import * as fsp from "node:fs/promises";
import * as path from "node:path";
import { pipeline } from "node:stream/promises";
import * as zlib from "node:zlib";

const block = 512;

class ChunkReader {
    private it: AsyncIterator<Buffer>;
    private buf: Buffer = Buffer.alloc(0);
    private done = false;

    constructor(source: AsyncIterable<Buffer>) {
        this.it = source[Symbol.asyncIterator]();
    }

    private async fill(): Promise<boolean> {
        if (this.done) {
            return false;
        }
        const r = await this.it.next();
        if (r.done) {
            this.done = true;
            return false;
        }
        this.buf = this.buf.length
            ? Buffer.concat([this.buf, r.value])
            : r.value;
        return true;
    }

    // Returns fewer than n bytes only at end of stream.
    async read(n: number): Promise<Buffer> {
        while (this.buf.length < n && (await this.fill())) {}
        const out = this.buf.subarray(0, n);
        this.buf = this.buf.subarray(out.length);
        return out;
    }

    async readSome(max: number): Promise<Buffer> {
        if (this.buf.length === 0) {
            await this.fill();
        }
        const out = this.buf.subarray(0, max);
        this.buf = this.buf.subarray(out.length);
        return out;
    }
}

function cstr(b: Buffer): string {
    const nul = b.indexOf(0);
    return b.toString("utf8", 0, nul < 0 ? b.length : nul);
}

function octal(b: Buffer): number {
    if (b[0] & 0x80) {
        let n = 0;
        for (let i = 1; i < b.length; i++) {
            n = n * 256 + b[i];
        }
        return n;
    }
    const s = cstr(b).trim();
    if (s === "") {
        return 0;
    }
    if (!/^[0-7]+$/.test(s)) {
        throw new Error("invalid number in tar header");
    }
    return Number.parseInt(s, 8);
}

function parsePax(data: Buffer): Record<string, string> {
    const out: Record<string, string> = {};
    let pos = 0;
    while (pos < data.length) {
        const sp = data.indexOf(0x20, pos);
        if (sp < 0) {
            break;
        }
        const len = Number.parseInt(data.toString("utf8", pos, sp), 10);
        if (!(len > 0)) {
            break;
        }
        const rec = data.toString("utf8", sp + 1, pos + len - 1);
        const eq = rec.indexOf("=");
        if (eq > 0) {
            out[rec.slice(0, eq)] = rec.slice(eq + 1);
        }
        pos += len;
    }
    return out;
}

export function safeEntryPath(name: string): string {
    const norm = name.replace(/\\/g, "/");
    if (
        norm.startsWith("/") ||
        /^[A-Za-z]:/.test(norm) ||
        norm.split("/").includes("..")
    ) {
        throw new Error(`unsafe path in archive: ${JSON.stringify(name)}`);
    }
    return norm.replace(/^(\.\/)+/, "").replace(/\/+$/, "");
}

export interface ExtractResult {
    files: string[];
}

export interface ExtractLimits {
    // Total decompressed bytes allowed: headers, metadata, file data and trailer.
    maxTotal: number;
    // Maximum number of headers/entries; defaults to what maxTotal can hold.
    maxEntries?: number;
    // Entry names (after cleaning) that may appear; others are an error.
    allow?: (name: string, isDir: boolean) => boolean;
}

const maxMeta = 64 << 10;
const maxTrailer = 1 << 20;

function checksumOk(h: Buffer): boolean {
    let sum = 0;
    for (let i = 0; i < block; i++) {
        sum += i >= 148 && i < 156 ? 0x20 : h[i];
    }
    return octal(h.subarray(148, 156)) === sum;
}

// Only regular files and directories are accepted; links and devices are
// an error so an archive cannot write outside destDir through them.
export async function extractTar(
    source: AsyncIterable<Buffer>,
    destDir: string,
    limits: ExtractLimits = { maxTotal: 512 << 20 },
): Promise<ExtractResult> {
    let total = 0;
    let entries = 0;
    const seen = new Set<string>();
    const rd = new ChunkReader(source);
    const files: string[] = [];
    const maxEntries =
        limits.maxEntries ?? Math.max(1, Math.floor(limits.maxTotal / block));
    const charge = (bytes: number) => {
        total += bytes;
        if (total > limits.maxTotal) {
            throw new Error("archive expands beyond the size limit");
        }
    };
    let longName: string | undefined;
    let pax: Record<string, string> = {};
    let globalPax: Record<string, string> = {};
    await fsp.mkdir(destDir, { recursive: true });
    for (;;) {
        const h = await rd.read(block);
        if (h.length < block) {
            throw new Error("truncated tar: missing end-of-archive marker");
        }
        charge(block);
        if (h.every((x) => x === 0)) {
            let drained = 0;
            for (;;) {
                const got = await rd.readSome(1 << 20);
                if (got.length === 0) {
                    return { files };
                }
                drained += got.length;
                charge(got.length);
                if (drained > maxTrailer) {
                    throw new Error("unexpected data after end of archive");
                }
            }
        }
        entries++;
        if (entries > maxEntries) {
            throw new Error(
                "archive expands beyond the size limit (too many entries)",
            );
        }
        if (!checksumOk(h)) {
            throw new Error("bad tar header checksum");
        }
        let size = octal(h.subarray(124, 136));
        const type = String.fromCharCode(h[156] || 0x30);
        const prefix = cstr(h.subarray(345, 500));
        let name = cstr(h.subarray(0, 100));
        if (prefix && h.toString("latin1", 257, 262) === "ustar") {
            name = `${prefix}/${name}`;
        }
        const padded = Math.ceil(size / block) * block;
        const meta = type === "x" || type === "g" || type === "L";
        if (size < 0 || !Number.isSafeInteger(size)) {
            throw new Error("invalid size in tar header");
        }
        if (meta) {
            if (size > maxMeta) {
                throw new Error("oversized tar metadata entry");
            }
            const data = await rd.read(padded);
            if (data.length < padded) {
                throw new Error("truncated tar entry");
            }
            charge(padded);
            const body = data.subarray(0, size);
            if (type === "L") {
                longName = cstr(body);
            } else if (type === "x") {
                pax = parsePax(body);
            } else {
                globalPax = { ...globalPax, ...parsePax(body) };
            }
            continue;
        }
        const effName = pax.path ?? globalPax.path ?? longName ?? name;
        if (pax.size !== undefined) {
            size = Number(pax.size);
            if (!Number.isSafeInteger(size) || size < 0) {
                throw new Error("invalid pax size");
            }
        }
        pax = {};
        longName = undefined;
        const mode = octal(h.subarray(100, 108));
        const isFile = type === "0" || type === "7";
        const isDir = type === "5";
        if (!isFile && !isDir) {
            throw new Error(
                `unsupported tar entry type ${JSON.stringify(type)}: ${effName}`,
            );
        }
        const rel = safeEntryPath(effName);
        if (rel === "" || rel === ".") {
            continue;
        }
        if (limits.allow && !limits.allow(rel, isDir)) {
            throw new Error(`unexpected entry in archive: ${rel}`);
        }
        if (seen.has(rel)) {
            throw new Error(`duplicate entry in archive: ${rel}`);
        }
        seen.add(rel);
        const target = path.join(destDir, ...rel.split("/"));
        if (isDir) {
            await fsp.mkdir(target, { recursive: true });
            continue;
        }
        charge(size);
        await fsp.mkdir(path.dirname(target), { recursive: true });
        const fh = await fsp.open(target, "w", mode & 0o777 || 0o644);
        try {
            let left = size;
            while (left > 0) {
                const chunk = await rd.readSome(Math.min(left, 1 << 20));
                if (chunk.length === 0) {
                    throw new Error("truncated tar entry");
                }
                await fh.write(chunk);
                left -= chunk.length;
            }
        } finally {
            await fh.close();
        }
        const pad = Math.ceil(size / block) * block - size;
        charge(pad);
        await skip(rd, pad);
        files.push(rel);
    }
}

async function skip(rd: ChunkReader, n: number): Promise<void> {
    let left = n;
    while (left > 0) {
        const got = await rd.readSome(Math.min(left, 1 << 20));
        if (got.length === 0) {
            throw new Error("truncated tar entry");
        }
        left -= got.length;
    }
}

export async function extractTarGz(
    file: string,
    destDir: string,
    limits?: ExtractLimits,
): Promise<ExtractResult> {
    const gunzip = zlib.createGunzip();
    const input = fs.createReadStream(file);
    const failed = pipeline(input, gunzip);
    try {
        const [res] = await Promise.all([
            extractTar(
                gunzip as unknown as AsyncIterable<Buffer>,
                destDir,
                limits,
            ),
            failed,
        ]);
        return res;
    } finally {
        input.destroy();
        gunzip.destroy();
        failed.catch(() => {});
    }
}
