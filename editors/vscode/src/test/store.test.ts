import * as assert from "node:assert/strict";
import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";
import { Readable } from "node:stream";
import { test } from "node:test";
import { display } from "../toolchain/buildid";
import { loadIndex, loadManifest, pickLatest } from "../toolchain/index";
import { lockStaleMs, Store } from "../toolchain/store";
import { extractTar, safeEntryPath } from "../toolchain/tar";
import { probeVersion } from "../toolchain/version";
import { h, makeTar, makeTarGz, startServer, testGet } from "./fixtures";

const platform = {
    os: process.platform === "win32" ? "windows" : "linux",
    arch: "amd64",
};
const t1 = {
    commit: h("aaaa1111aaaa2222"),
    commitTime: "2026-12-14T10:00:00Z",
};
const t2 = {
    commit: h("bbbb2222bbbb3333"),
    commitTime: "2026-12-16T10:00:00Z",
    compat: "0.1",
};

async function tmp(): Promise<string> {
    return fs.mkdtemp(path.join(os.tmpdir(), "kigumi-store-"));
}

async function setup() {
    const srv = await startServer([t1, t2], platform);
    const root = await tmp();
    const store = new Store(path.join(root, "toolchains"), platform);
    const { index } = await loadIndex(
        srv.index([], platform),
        undefined,
        testGet,
    );
    return { srv, root, store, index };
}

test("install lays out <date>-<12hex>/kigumi + manifest.json and leaves no staging", async () => {
    const { srv, root, store, index } = await setup();
    try {
        const build = pickLatest(index, { channel: "builds", platform }).build;
        assert.ok(build);
        const manifest = await loadManifest(build, testGet);
        const done = await store.install({
            build,
            manifest,
            platform,
            get: testGet,
        });
        assert.equal(done.id, "2026-12-16-bbbb2222bbbb");
        const names = await fs.readdir(path.join(root, "toolchains"));
        assert.deepEqual(names, [done.id]);
        const files = (await fs.readdir(done.dir)).sort();
        assert.deepEqual(files, ["kigumi", "manifest.json"]);
        const stored = JSON.parse(
            await fs.readFile(path.join(done.dir, "manifest.json"), "utf8"),
        );
        assert.equal(stored.commit, t2.commit);
        assert.equal(stored.obtained, "release");
        assert.equal(stored.compat, "0.1");
        if (process.platform !== "win32") {
            const p = await probeVersion(done.bin);
            assert.ok(p.kind === "ok" && p.info.commit === t2.commit);
        }
        assert.deepEqual(
            (await store.list()).map((b) => b.id),
            [done.id],
        );
        assert.equal((await store.find("bbbb"))?.id, done.id);
        assert.ok(await store.uninstall(done.id));
        assert.deepEqual(await store.list(), []);
        assert.ok(!(await store.uninstall("../x")));
    } finally {
        await srv.close();
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("a sha256 mismatch installs nothing and leaves no staging dir", async () => {
    const srv = await startServer([{ ...t2, corruptSha: true }], platform);
    const root = await tmp();
    const store = new Store(path.join(root, "toolchains"), platform);
    try {
        const { index } = await loadIndex(
            srv.index([], platform),
            undefined,
            testGet,
        );
        const build = index.builds[0];
        const manifest = await loadManifest(build, testGet);
        await assert.rejects(
            store.install({ build, manifest, platform, get: testGet }),
            /sha256 mismatch/,
        );
        assert.deepEqual(await fs.readdir(path.join(root, "toolchains")), []);
        assert.deepEqual(await store.list(), []);
    } finally {
        await srv.close();
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("a failing smoke test leaves nothing installed", async () => {
    const { srv, root, store, index } = await setup();
    try {
        const build = index.builds[0];
        const manifest = await loadManifest(build, testGet);
        await assert.rejects(
            store.install({
                get: testGet,
                build,
                manifest,
                platform,
                verify: async () => {
                    throw new Error("wrong commit");
                },
            }),
            /wrong commit/,
        );
        assert.deepEqual(await fs.readdir(path.join(root, "toolchains")), []);
    } finally {
        await srv.close();
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("a tampered manifest is rejected by the index digest", async () => {
    const { srv, root, index } = await setup();
    try {
        const build = { ...index.builds[0], manifestSha256: "0".repeat(64) };
        await assert.rejects(loadManifest(build, testGet), /checksum mismatch/);
    } finally {
        await srv.close();
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("prune keeps pinned builds and removes the least recently used", async () => {
    const { srv, root, store, index } = await setup();
    try {
        const ids: string[] = [];
        for (const [i, b] of index.builds.entries()) {
            const done = await store.install({
                get: testGet,
                build: b,
                manifest: await loadManifest(b, testGet),
                platform,
                now: () => new Date(2026, 11, 10 + i),
            });
            ids.push(done.id);
        }
        const oldest = (await store.list()).sort((a, b) =>
            a.lastUsedAt.localeCompare(b.lastUsedAt),
        )[0];
        const other = ids.find((id) => id !== oldest.id);
        assert.deepEqual(await store.prune(new Set([oldest.id]), 1), [other]);
        assert.deepEqual(
            (await store.list()).map((b) => b.id),
            [oldest.id],
        );
    } finally {
        await srv.close();
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("concurrent installs serialize across a stale lock takeover", async () => {
    const root = await tmp();
    const dir = path.join(root, "toolchains");
    const build = {
        ...t2,
        source: { repository: "https://example.invalid/repo.git" },
    };
    let active = 0;
    let maxActive = 0;
    const store = new Store(dir, platform, async (opts) => {
        active++;
        maxActive = Math.max(maxActive, active);
        await new Promise((r) => setTimeout(r, 40));
        await fs.writeFile(opts.destination, "built");
        active--;
        return { sha256: "ab".repeat(32) };
    });
    try {
        await fs.mkdir(dir, { recursive: true });
        const lock = path.join(dir, `.lock-${display(t2)}`);
        await fs.writeFile(lock, "99999999:stale");
        const old = new Date(Date.now() - lockStaleMs - 1000);
        await fs.utimes(lock, old, old);
        const results = await Promise.all(
            Array.from({ length: 3 }, () =>
                store.installSource({ build, verify: async () => {} }),
            ),
        );
        assert.ok(results.every((r) => r.id === display(t2)));
        assert.equal(maxActive, 1);
        assert.deepEqual(await fs.readdir(dir), [display(t2)]);
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("a stale lock owner does not remove a new owner's lock", async () => {
    const root = await tmp();
    const dir = path.join(root, "toolchains");
    const build = {
        ...t2,
        source: { repository: "https://example.invalid/repo.git" },
    };
    let release!: () => void;
    const gate = new Promise<void>((r) => {
        release = r;
    });
    let started!: () => void;
    const compiled = new Promise<void>((r) => {
        started = r;
    });
    const store = new Store(dir, platform, async (opts) => {
        started();
        await gate;
        await fs.writeFile(opts.destination, "built");
        return { sha256: "ab".repeat(32) };
    });
    try {
        const pending = store.installSource({
            build,
            verify: async () => {},
        });
        await compiled;
        const lock = path.join(dir, `.lock-${display(t2)}`);
        const replacement = `${process.pid}:new-owner-token`;
        await fs.writeFile(lock, replacement);
        const now = new Date();
        await fs.utimes(lock, now, now);
        release();
        const done = await pending;
        assert.equal(done.id, display(t2));
        assert.equal(await fs.readFile(lock, "utf8"), replacement);
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("a lock read error waits until the deadline instead of spinning", async () => {
    const root = await tmp();
    const dir = path.join(root, "toolchains");
    const id = display(t2);
    try {
        await fs.mkdir(path.join(dir, `.lock-${id}`), { recursive: true });
        const store = new Store(dir, platform);
        const lock = (
            store as unknown as {
                lock(
                    id: string,
                    waitMs?: number,
                    signal?: AbortSignal,
                ): Promise<() => Promise<void>>;
            }
        ).lock.bind(store);
        const start = Date.now();
        await assert.rejects(lock(id, 250), /timed out waiting/);
        assert.ok(Date.now() - start < 3000);
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("cleanStaging removes staging dirs of dead processes only", async () => {
    const root = await tmp();
    const store = new Store(path.join(root, "toolchains"), platform);
    try {
        const dead = path.join(root, "toolchains", ".staging-x-999999999");
        const mine = path.join(root, "toolchains", `.staging-y-${process.pid}`);
        await fs.mkdir(dead, { recursive: true });
        await fs.mkdir(mine, { recursive: true });
        await store.cleanStaging();
        assert.deepEqual(await fs.readdir(path.join(root, "toolchains")), []);
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("display of an installed build matches its directory", () => {
    assert.equal(display(t2), "2026-12-16-bbbb2222bbbb");
});

test("tar extraction rejects path traversal and rejects links", async () => {
    const root = await tmp();
    try {
        const bad = makeTar([{ name: "../evil", data: "x" }]);
        await assert.rejects(
            extractTar(Readable.from([bad]), path.join(root, "a")),
            /unsafe path/,
        );
        const abs = makeTar([{ name: "/etc/evil", data: "x" }]);
        await assert.rejects(
            extractTar(Readable.from([abs]), path.join(root, "b")),
            /unsafe path/,
        );
        const ok = makeTar([
            { name: "dir/", type: "5" },
            { name: "dir/f", data: "hello" },
        ]);
        const res = await extractTar(Readable.from([ok]), path.join(root, "c"));
        assert.deepEqual(res.files, ["dir/f"]);
        assert.equal(
            await fs.readFile(path.join(root, "c", "dir", "f"), "utf8"),
            "hello",
        );
        await assert.rejects(
            extractTar(
                Readable.from([makeTar([{ name: "link", type: "2" }])]),
                path.join(root, "d"),
            ),
            /unsupported tar entry/,
        );
        await assert.rejects(fs.access(path.join(root, "evil")));
        assert.equal(safeEntryPath("./a/b/"), "a/b");
        assert.throws(() => safeEntryPath("C:/x"));
        assert.throws(() => safeEntryPath("a/../b"));
        assert.ok(makeTarGz([]).length > 0);
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("tar extraction handles chunk boundaries and large files", async () => {
    const root = await tmp();
    try {
        const big = "x".repeat(3_000_000);
        const tar = makeTar([
            { name: "big", data: big },
            { name: "small", data: "s" },
        ]);
        const chunks: Buffer[] = [];
        for (let i = 0; i < tar.length; i += 777) {
            chunks.push(tar.subarray(i, i + 777));
        }
        await extractTar(Readable.from(chunks), path.join(root, "o"));
        assert.equal(
            (await fs.readFile(path.join(root, "o", "big"), "utf8")).length,
            big.length,
        );
        assert.equal(
            await fs.readFile(path.join(root, "o", "small"), "utf8"),
            "s",
        );
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});
