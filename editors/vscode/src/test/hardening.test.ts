import * as assert from "node:assert/strict";
import * as fs from "node:fs/promises";
import * as http from "node:http";
import type { AddressInfo } from "node:net";
import * as os from "node:os";
import * as path from "node:path";
import { Readable } from "node:stream";
import { test } from "node:test";
import {
    loadIndex,
    loadManifest,
    maxIndexBytes,
    parseIndex,
    parseManifest,
} from "../toolchain/index";
import { checkUrl, makeGet, readCapped } from "../toolchain/net";
import { findOnPath } from "../toolchain/pathenv";
import { lockStaleMs, Store } from "../toolchain/store";
import { extractTar } from "../toolchain/tar";
import {
    activeSkips,
    addSkip,
    dueForCheck,
    headInFuture,
    removeSkip,
    skipTtlMs,
} from "../toolchain/update";
import { probeVersion } from "../toolchain/version";
import { fakeBinary, h, makeTar, startServer, testGet } from "./fixtures";

const platform = { os: "linux", arch: "amd64" };
const t2 = {
    commit: h("bbbb2222bbbb3333"),
    commitTime: "2026-12-16T10:00:00Z",
};

const tmp = () => fs.mkdtemp(path.join(os.tmpdir(), "kigumi-hard-"));
const sha = "0".repeat(64);
const goodBuild = {
    commit: h("aaaa"),
    commitTime: "2026-12-16T00:00:00Z",
    manifestUrl: "https://x/m.json",
    manifestSha256: sha,
};

function indexOf(build: object): string {
    return JSON.stringify({ formatVersion: 1, builds: [build] });
}

// 1. identity validation
test("index and manifest reject commits that are not 40 hex digits", () => {
    for (const bad of [
        "../../../pwned",
        "aaaa",
        h("aaaa").toUpperCase() + "0",
        "g".repeat(40),
    ]) {
        assert.throws(
            () => parseIndex(indexOf({ ...goodBuild, commit: bad })),
            /40 hex/,
        );
        assert.throws(
            () =>
                parseManifest(
                    JSON.stringify({
                        formatVersion: 2,
                        commit: bad,
                        commitTime: "2026-12-16T00:00:00Z",
                        assets: [],
                    }),
                ),
            /40 hex/,
        );
    }
    assert.throws(
        () => parseIndex(indexOf({ ...goodBuild, commitTime: "yesterday" })),
        /RFC 3339/,
    );
    assert.throws(
        () => parseIndex(indexOf({ ...goodBuild, commitTime: "2026-12-16" })),
        /RFC 3339/,
    );
});

test("manifestSha256, asset sha256 and asset size are mandatory and bounded", () => {
    const { manifestSha256: _drop, ...noSha } = goodBuild;
    assert.throws(() => parseIndex(indexOf(noSha)), /manifestSha256/);
    const m = (asset: object) =>
        JSON.stringify({
            formatVersion: 2,
            commit: h("aaaa"),
            commitTime: "2026-12-16T00:00:00Z",
            assets: [asset],
        });
    const a = { name: "a.tar.gz", sha256: sha, size: 10, unpackedSize: 20 };
    assert.ok(parseManifest(m(a)));
    assert.throws(() => parseManifest(m({ ...a, size: undefined })), /size/);
    assert.throws(() => parseManifest(m({ ...a, size: 0 })), /size/);
    assert.throws(() => parseManifest(m({ ...a, size: 1e12 })), /size/);
    assert.throws(() => parseManifest(m({ ...a, sha256: "ab" })), /sha256/);
    assert.throws(
        () => parseManifest(m({ ...a, name: "../a" })),
        /unsafe asset name/,
    );
    assert.throws(() => parseManifest(m({ ...a, url: "ftp://x/a" })), /https/);
});

test("the store refuses forged identities and never writes or removes outside its root", async () => {
    const root = await tmp();
    const store = new Store(path.join(root, "toolchains"), platform);
    try {
        const forged = {
            commit: "../../../pwned",
            commitTime: "2026-12-16T00:00:00Z",
        };
        await assert.rejects(
            store.install({
                build: {
                    ...forged,
                    manifestUrl: "https://x",
                    manifestSha256: sha,
                },
                manifest: { ...forged, assets: [] },
                platform,
                get: testGet,
            }),
            /invalid build identity/,
        );
        assert.deepEqual(await fs.readdir(root), []);

        const victim = path.join(root, "victim");
        await fs.mkdir(victim);
        await fs.writeFile(path.join(victim, "keep"), "x");
        await fs.mkdir(path.join(root, "toolchains"), { recursive: true });
        const id = "2026-12-16-aaaaaaaaaaaa";
        await fs.symlink(victim, path.join(root, "toolchains", id));
        await assert.rejects(store.uninstall(id), /not inside the store/);
        assert.equal(await fs.readFile(path.join(victim, "keep"), "utf8"), "x");
        assert.equal(await store.uninstall("../victim"), false);
        assert.deepEqual(await store.list(), []);
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});

// 2. size caps
test("index and manifest bodies are capped", async () => {
    const srv = http.createServer((_, res) =>
        res.end(Buffer.alloc(maxIndexBytes + 10)),
    );
    await new Promise<void>((r) => srv.listen(0, "127.0.0.1", r));
    const url = `http://127.0.0.1:${(srv.address() as AddressInfo).port}/`;
    try {
        await assert.rejects(
            readCapped(await testGet(url), maxIndexBytes),
            /larger than/,
        );
        await assert.rejects(loadIndex(url, undefined, testGet), /larger than/);
    } finally {
        srv.closeAllConnections();
        srv.close();
    }
});

test("a body larger than the manifest size is cut off and nothing is installed", async () => {
    const root = await tmp();
    const store = new Store(path.join(root, "toolchains"), platform);
    const srv = await startServer([{ ...t2, oversize: true }], platform);
    try {
        const { index } = await loadIndex(
            srv.index([], platform),
            undefined,
            testGet,
        );
        const manifest = await loadManifest(index.builds[0], testGet);
        await assert.rejects(
            store.install({
                build: index.builds[0],
                manifest,
                platform,
                get: testGet,
            }),
            /larger than the expected/,
        );
        assert.deepEqual(await fs.readdir(path.join(root, "toolchains")), []);
    } finally {
        await srv.close();
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("an archive with unexpected entries is rejected", async () => {
    const root = await tmp();
    const store = new Store(path.join(root, "toolchains"), platform);
    const srv = await startServer(
        [{ ...t2, extraEntries: [{ name: "evil.sh", data: "x" }] }],
        platform,
    );
    try {
        const { index } = await loadIndex(
            srv.index([], platform),
            undefined,
            testGet,
        );
        const manifest = await loadManifest(index.builds[0], testGet);
        await assert.rejects(
            store.install({
                build: index.builds[0],
                manifest,
                platform,
                get: testGet,
            }),
            /unexpected entry/,
        );
        assert.deepEqual(await fs.readdir(path.join(root, "toolchains")), []);
    } finally {
        await srv.close();
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("extraction stops at the expansion cap", async () => {
    const root = await tmp();
    try {
        const tar = makeTar([{ name: "kigumi", data: "x".repeat(10_000) }]);
        await assert.rejects(
            extractTar(Readable.from([tar]), path.join(root, "o"), {
                maxTotal: 100,
            }),
            /size limit/,
        );
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});

function paxPath(pathName: string): string {
    const rec = ` path=${pathName}\n`;
    let len = rec.length + 2;
    while (String(len).length + rec.length !== len) {
        len = String(len).length + rec.length;
    }
    return `${len}${rec}`;
}

test("repeated metadata headers are charged against the expansion cap", async () => {
    const root = await tmp();
    try {
        const metadata = Array.from({ length: 8 }, (_, i) => ({
            name: `PaxHeaders/${i}`,
            type: i % 2 === 0 ? "x" : "L",
            data: i % 2 === 0 ? paxPath(`f${i}`) : `long-name-${i}\0`,
        }));
        const tar = makeTar(metadata);
        await assert.rejects(
            extractTar(Readable.from([tar]), path.join(root, "pax"), {
                maxTotal: 2048,
            }),
            /size limit/,
        );
        await assert.rejects(
            extractTar(Readable.from([tar]), path.join(root, "pax-entries"), {
                maxTotal: 1 << 20,
                maxEntries: 4,
            }),
            /too many entries|size limit/,
        );
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("zero-size entries and trailers are charged against the expansion cap", async () => {
    const root = await tmp();
    try {
        const tar = makeTar(
            Array.from({ length: 20 }, (_, i) => ({
                name: `empty-${i}`,
            })),
        );
        await assert.rejects(
            extractTar(Readable.from([tar]), path.join(root, "zero"), {
                maxTotal: 2048,
            }),
            /size limit/,
        );
        await assert.rejects(
            extractTar(Readable.from([tar]), path.join(root, "entries"), {
                maxTotal: 1 << 20,
                maxEntries: 3,
            }),
            /too many entries|size limit/,
        );
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("tar metadata still overrides entry names within the limits", async () => {
    const root = await tmp();
    try {
        const tar = makeTar([
            { name: "PaxHeaders/a", type: "x", data: paxPath("pax/name.txt") },
            { name: "placeholder", data: "pax" },
            { name: "LongLink", type: "L", data: "long/name\0" },
            { name: "placeholder2", data: "long" },
        ]);
        const res = await extractTar(
            Readable.from([tar]),
            path.join(root, "meta"),
        );
        assert.deepEqual(res.files, ["pax/name.txt", "long/name"]);
        assert.equal(
            await fs.readFile(
                path.join(root, "meta", "pax", "name.txt"),
                "utf8",
            ),
            "pax",
        );
        assert.equal(
            await fs.readFile(path.join(root, "meta", "long", "name"), "utf8"),
            "long",
        );
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});

// 3. probe
test("a binary that ignores SIGTERM is killed at the deadline", async () => {
    if (process.platform === "win32") {
        return;
    }
    const dir = await tmp();
    try {
        const bin = path.join(dir, "kigumi");
        await fs.writeFile(
            bin,
            "#!/bin/sh\ntrap '' TERM\nwhile :; do :; done\n",
            { mode: 0o755 },
        );
        const start = Date.now();
        const p = await probeVersion(bin, 400);
        assert.equal(p.kind, "timeout");
        assert.ok(Date.now() - start < 3000);
        const noisy = path.join(dir, "noisy");
        await fs.writeFile(noisy, "#!/bin/sh\nyes | head -c 2000000\n", {
            mode: 0o755,
        });
        assert.equal((await probeVersion(noisy, 3000)).kind, "unknown");
        const ok = path.join(dir, "ok");
        await fs.writeFile(ok, fakeBinary(h("abcd")), { mode: 0o755 });
        assert.equal((await probeVersion(ok, 3000)).kind, "ok");
        await fs.writeFile(path.join(dir, "plain"), "x", { mode: 0o644 });
        assert.equal(
            (await probeVersion(path.join(dir, "plain"))).kind,
            "denied",
        );
    } finally {
        await fs.rm(dir, { recursive: true, force: true });
    }
});

// 4 and 5. skip list, index freshness
test("skip entries expire and can be removed", () => {
    const now = 1_000_000;
    let list: unknown = addSkip(undefined, "a", now);
    list = addSkip(list, "b", now);
    assert.deepEqual(activeSkips(list, now + 1), ["a", "b"]);
    assert.deepEqual(activeSkips(list, now + skipTtlMs + 1), []);
    assert.deepEqual(activeSkips(removeSkip(list, "a", now), now), ["b"]);
    assert.deepEqual(activeSkips(["old", "string", "format"], now), []);
});

test("a head far in the future is not trusted and a future lastCheck is due", () => {
    const now = Date.parse("2026-12-16T00:00:00Z");
    assert.ok(
        headInFuture(
            { commit: h("a"), commitTime: "2999-01-01T00:00:00Z" },
            now,
        ),
    );
    assert.ok(
        !headInFuture(
            { commit: h("a"), commitTime: "2026-12-16T12:00:00Z" },
            now,
        ),
    );
    assert.ok(dueForCheck(now + 10_000, now));
});

// 5. transport
test("only https URLs are fetched; redirects are checked too", async () => {
    assert.throws(() => checkUrl("http://example.com/index.json"), /https/);
    assert.throws(() => checkUrl("file:///etc/passwd"), /https/);
    assert.throws(() => checkUrl("ftp://example.com/x"), /https/);
    assert.ok(checkUrl("https://example.com/x"));
    await assert.rejects(makeGet()("http://127.0.0.1:1/x"), /https/);

    const srv = http.createServer((_, res) => {
        res.statusCode = 302;
        res.setHeader("Location", "ftp://example.com/x");
        res.end();
    });
    await new Promise<void>((r) => srv.listen(0, "127.0.0.1", r));
    try {
        const url = `http://127.0.0.1:${(srv.address() as AddressInfo).port}/`;
        await assert.rejects(testGet(url), /https/);
    } finally {
        srv.close();
    }
});

test("an unresponsive server times out", async () => {
    const srv = http.createServer(() => {});
    await new Promise<void>((r) => srv.listen(0, "127.0.0.1", r));
    try {
        const get = makeGet({ allowInsecure: true, headersTimeoutMs: 200 });
        await assert.rejects(
            get(`http://127.0.0.1:${(srv.address() as AddressInfo).port}/`),
            /no response/,
        );
    } finally {
        srv.closeAllConnections();
        srv.close();
    }
});

test("https goes through the configured proxy with CONNECT", async () => {
    const seen: string[] = [];
    const proxy = http.createServer();
    proxy.on("connect", (req, socket) => {
        seen.push(req.url ?? "");
        socket.end("HTTP/1.1 502 Bad Gateway\r\n\r\n");
    });
    await new Promise<void>((r) => proxy.listen(0, "127.0.0.1", r));
    try {
        const get = makeGet({
            proxy: {
                url: `http://127.0.0.1:${(proxy.address() as AddressInfo).port}`,
                strictSSL: true,
            },
        });
        await assert.rejects(get("https://index.invalid/index.json"));
        assert.deepEqual(seen, ["index.invalid:443"]);
    } finally {
        proxy.close();
    }
});

// 6. concurrency
test("concurrent installs of one build both succeed and leave one directory", async () => {
    const root = await tmp();
    const store = new Store(path.join(root, "toolchains"), platform);
    const srv = await startServer([t2], platform);
    try {
        const { index } = await loadIndex(
            srv.index([], platform),
            undefined,
            testGet,
        );
        const build = index.builds[0];
        const manifest = await loadManifest(build, testGet);
        const run = () =>
            store.install({ build, manifest, platform, get: testGet });
        const [a, b] = await Promise.all([run(), run()]);
        assert.equal(a.id, b.id);
        assert.deepEqual(await fs.readdir(path.join(root, "toolchains")), [
            a.id,
        ]);
    } finally {
        await srv.close();
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("an existing build that verifies is reused, and a stale lock is taken over", async () => {
    const root = await tmp();
    const store = new Store(path.join(root, "toolchains"), platform);
    const srv = await startServer([t2], platform);
    try {
        const { index } = await loadIndex(
            srv.index([], platform),
            undefined,
            testGet,
        );
        const build = index.builds[0];
        const manifest = await loadManifest(build, testGet);
        const first = await store.install({
            build,
            manifest,
            platform,
            get: testGet,
        });
        const hitsBefore = srv.hits.length;
        const again = await store.install({
            build,
            manifest,
            platform,
            get: testGet,
            verify: async () => {},
        });
        assert.equal(again.id, first.id);
        assert.equal(srv.hits.length, hitsBefore);

        const lock = path.join(root, "toolchains", `.lock-${first.id}`);
        await fs.writeFile(lock, "");
        const old = new Date(Date.now() - lockStaleMs - 1000);
        await fs.utimes(lock, old, old);
        assert.equal(
            (await store.install({ build, manifest, platform, get: testGet }))
                .id,
            first.id,
        );
        await assert.rejects(fs.access(lock));
    } finally {
        await srv.close();
        await fs.rm(root, { recursive: true, force: true });
    }
});

// 8. tar and PATH
test("tar rejects truncation, bad numbers, duplicates, links and bad checksums", async () => {
    const root = await tmp();
    let n = 0;
    const out = () => path.join(root, `o${n++}`);
    try {
        await assert.rejects(
            extractTar(
                Readable.from([
                    makeTar([{ name: "kigumi", data: "x" }], false),
                ]),
                out(),
            ),
            /truncated/,
        );
        await assert.rejects(
            extractTar(
                Readable.from([
                    makeTar([
                        { name: "kigumi", data: "x", sizeField: "zzzz\0" },
                    ]),
                ]),
                out(),
            ),
            /invalid number/,
        );
        await assert.rejects(
            extractTar(
                Readable.from([
                    makeTar([
                        { name: "kigumi", data: "x" },
                        { name: "kigumi", data: "y" },
                    ]),
                ]),
                out(),
            ),
            /duplicate/,
        );
        for (const type of ["1", "2", "3", "6"]) {
            await assert.rejects(
                extractTar(
                    Readable.from([makeTar([{ name: "kigumi", type }])]),
                    out(),
                ),
                /unsupported tar entry/,
            );
        }
        const bad = makeTar([{ name: "kigumi", data: "x" }]);
        bad[0] ^= 1;
        await assert.rejects(
            extractTar(Readable.from([bad]), out()),
            /checksum/,
        );
        const cut = makeTar([
            { name: "kigumi", data: "x".repeat(1000) },
        ]).subarray(0, 700);
        await assert.rejects(
            extractTar(Readable.from([cut]), out()),
            /truncated/,
        );
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("on Windows only kigumi.exe is looked up", async () => {
    const dir = await tmp();
    try {
        await fs.writeFile(path.join(dir, "kigumi.cmd"), "");
        assert.equal(await findOnPath("kigumi", dir, true), undefined);
        await fs.writeFile(path.join(dir, "kigumi.exe"), "");
        assert.equal(
            await findOnPath("kigumi", dir, true),
            path.join(dir, "kigumi.exe"),
        );
    } finally {
        await fs.rm(dir, { recursive: true, force: true });
    }
});

// 9. design
test("autoUpdate defaults to prompt and its description warns about unsigned builds", async () => {
    const pkg = JSON.parse(
        await fs.readFile(
            path.join(__dirname, "..", "..", "package.json"),
            "utf8",
        ),
    );
    const p =
        pkg.contributes.configuration.properties["kigumi.toolchain.autoUpdate"];
    assert.equal(p.default, "prompt");
    assert.match(p.description, /signed/);
    assert.ok(
        pkg.capabilities.untrustedWorkspaces.restrictedConfigurations.includes(
            "kigumi.toolchain.autoUpdate",
        ),
    );
});
