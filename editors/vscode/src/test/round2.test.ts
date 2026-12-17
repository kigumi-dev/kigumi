import * as assert from "node:assert/strict";
import * as fs from "node:fs/promises";
import * as http from "node:http";
import type { AddressInfo } from "node:net";
import * as os from "node:os";
import * as path from "node:path";
import { test } from "node:test";
import { checkEnv } from "../../scripts/check-env.mjs";
import { type ServerClient, ServerController } from "../toolchain/controller";
import { loadIndex, loadManifest } from "../toolchain/index";
import {
    bypassProxy,
    makeGet,
    parseProxyUrl,
    readCapped,
} from "../toolchain/net";
import { type ResolveEnv, resolve } from "../toolchain/resolve";
import { Store } from "../toolchain/store";
import { switchBuild } from "../toolchain/switch";
import { checkHead } from "../toolchain/yank";
import { h, startServer, testGet } from "./fixtures";

const platform = { os: "linux", arch: "amd64" };
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

// 1. server lifecycle
class FakeClient implements ServerClient {
    started = false;
    stopped = false;
    disposed = false;
    constructor(
        private readonly world: FakeWorld,
        readonly failStart: boolean,
    ) {}
    async start() {
        this.world.live++;
        this.world.maxLive = Math.max(this.world.maxLive, this.world.live);
        await sleep(5);
        if (this.failStart) {
            throw new Error("start failed");
        }
        this.started = true;
    }
    async stop() {
        if (!this.started) {
            throw new Error("not running");
        }
        this.stopped = true;
    }
    dispose() {
        this.disposed = true;
        this.world.live--;
    }
}

class FakeWorld {
    live = 0;
    maxLive = 0;
    clients: FakeClient[] = [];
    failures: boolean[] = [];
    logs: string[] = [];
    controller = new ServerController<string>({
        resolve: async () => "bin",
        create: () => {
            const c = new FakeClient(this, this.failures.shift() ?? false);
            this.clients.push(c);
            return c;
        },
        log: (m) => this.logs.push(m),
    });
}

test("a failed start leaves no client behind, and the next restart works", async () => {
    const w = new FakeWorld();
    w.failures = [true, false];
    assert.equal(await w.controller.restart(), false);
    assert.equal(w.controller.running, false);
    assert.ok(w.clients[0].disposed);
    assert.equal(await w.controller.restart(), true);
    assert.equal(w.clients.length, 2);
    assert.ok(w.controller.running);
    assert.ok(!w.clients[1].disposed);
});

test("a stop that throws is logged and does not wedge the controller", async () => {
    const w = new FakeWorld();
    assert.equal(await w.controller.restart(), true);
    w.clients[0].stop = async () => {
        throw new Error("boom");
    };
    assert.equal(await w.controller.restart(), true);
    assert.ok(w.logs.some((l) => l.includes("boom")));
    assert.equal(w.clients.length, 2);
});

test("overlapping restarts are serialized and leave exactly one server", async () => {
    const w = new FakeWorld();
    await Promise.all([
        w.controller.restart(),
        w.controller.restart(),
        w.controller.restart(),
    ]);
    assert.equal(w.maxLive, 1);
    assert.equal(w.live, 1);
    assert.equal(w.clients.length, 3);
    await w.controller.stop();
    assert.equal(w.live, 0);
});

test("nothing to start reports failure without creating a client", async () => {
    const c = new ServerController<string>({
        resolve: async () => undefined,
        create: () => {
            throw new Error("must not be called");
        },
        log: () => {},
    });
    assert.equal(await c.restart(), false);
});

// 3. switch with rollback
function switchWorld(restarts: boolean[]) {
    const calls: string[] = [];
    return {
        calls,
        deps: {
            setCurrent: async (id: string | undefined) => {
                calls.push(`current=${id}`);
            },
            setPrevious: async (id: string | undefined) => {
                calls.push(`previous=${id}`);
            },
            skip: async (id: string) => {
                calls.push(`skip=${id}`);
            },
            restart: async () => {
                calls.push("restart");
                return restarts.shift() ?? true;
            },
        },
    };
}

test("switchBuild: success", async () => {
    const w = switchWorld([true]);
    assert.deepEqual(await switchBuild(w.deps, "old", "new"), {
        ok: true,
        recovered: true,
    });
    assert.deepEqual(w.calls, ["previous=old", "current=new", "restart"]);
});

test("switchBuild: failed start with a previous build restores and restarts it", async () => {
    const w = switchWorld([false, true]);
    assert.deepEqual(await switchBuild(w.deps, "old", "new"), {
        ok: false,
        recovered: true,
    });
    assert.deepEqual(w.calls, [
        "previous=old",
        "current=new",
        "restart",
        "skip=new",
        "current=old",
        "restart",
    ]);
});

test("switchBuild: failed start without a previous build still restarts", async () => {
    const w = switchWorld([false, true]);
    const r = await switchBuild(w.deps, undefined, "new");
    assert.deepEqual(r, { ok: false, recovered: true });
    assert.equal(w.calls.filter((c) => c === "restart").length, 2);
    assert.ok(w.calls.includes("current=undefined"));
    const dead = switchWorld([false, false]);
    assert.deepEqual(await switchBuild(dead.deps, undefined, "new"), {
        ok: false,
        recovered: false,
    });
});

// 3. yanked head
test("checkHead tells a yank from a rollback", () => {
    const seen = { commit: h("bbbb"), commitTime: "2026-12-16T00:00:00Z" };
    const older = { commit: h("aaaa"), commitTime: "2026-12-15T00:00:00Z" };
    const newer = { commit: h("cccc"), commitTime: "2026-12-17T00:00:00Z" };
    assert.equal(checkHead(newer, seen, new Set([newer.commit])), "ok");
    assert.equal(checkHead(undefined, seen, new Set()), "ok");
    assert.equal(checkHead(older, undefined, new Set()), "ok");
    assert.equal(checkHead(older, seen, new Set([older.commit])), "yanked");
    assert.equal(
        checkHead(older, seen, new Set([older.commit, seen.commit])),
        "rollback",
    );
});

// 2. expansion cap and transport deadlines
test("an archive that expands past the declared size is rejected and cleaned up", async () => {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), "kigumi-r2-"));
    const store = new Store(path.join(root, "toolchains"), platform);
    const big = `#!/bin/sh\n${"#".repeat(3_000_000)}\n`;
    const srv = await startServer(
        [
            {
                commit: h("bbbb2222"),
                commitTime: "2026-12-16T10:00:00Z",
                script: big,
                unpackedSize: 100,
            },
        ],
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
            /size limit/,
        );
        assert.deepEqual(await fs.readdir(path.join(root, "toolchains")), []);
    } finally {
        await srv.close();
        await fs.rm(root, { recursive: true, force: true });
    }
});

test("a proxy that never answers CONNECT times out", async () => {
    const proxy = http.createServer();
    const sockets: import("node:stream").Duplex[] = [];
    proxy.on("connect", (_req, socket) => sockets.push(socket));
    await new Promise<void>((r) => proxy.listen(0, "127.0.0.1", r));
    try {
        const get = makeGet({
            proxy: {
                url: `127.0.0.1:${(proxy.address() as AddressInfo).port}`,
                strictSSL: true,
            },
            headersTimeoutMs: 300,
        });
        const start = Date.now();
        await assert.rejects(get("https://index.invalid/x"));
        assert.ok(Date.now() - start < 3000);
    } finally {
        for (const s of sockets) {
            s.destroy();
        }
        proxy.close();
    }
});

test("a server that drips the body hits the overall deadline, and abort cancels", async () => {
    const srv = http.createServer((_, res) => {
        res.write("x");
        const t = setInterval(() => res.write("x"), 50);
        res.on("close", () => clearInterval(t));
    });
    await new Promise<void>((r) => srv.listen(0, "127.0.0.1", r));
    const url = `http://127.0.0.1:${(srv.address() as AddressInfo).port}/`;
    try {
        const res = await testGet(url, { deadlineMs: 300 });
        await assert.rejects(readCapped(res, 1 << 20));
        const ac = new AbortController();
        const pending = testGet(url, { signal: ac.signal });
        const res2 = await pending;
        setTimeout(() => ac.abort(), 50);
        await assert.rejects(readCapped(res2, 1 << 20));
    } finally {
        srv.closeAllConnections();
        srv.close();
    }
});

test("proxy URL parsing and NO_PROXY", () => {
    assert.deepEqual(parseProxyUrl("127.0.0.1:3128"), {
        secure: false,
        host: "127.0.0.1",
        port: 3128,
        auth: undefined,
    });
    assert.equal(parseProxyUrl("http://[::1]:8080").host, "::1");
    assert.equal(parseProxyUrl("https://proxy.example").secure, true);
    assert.equal(parseProxyUrl("https://proxy.example").port, 443);
    assert.equal(parseProxyUrl("http://u%40x:p%3Aw@proxy:1").auth, "u@x:p:w");
    assert.ok(bypassProxy("index.corp.example", "localhost, .corp.example"));
    assert.ok(bypassProxy("corp.example", "corp.example:443"));
    assert.ok(bypassProxy("anything", "*"));
    assert.ok(!bypassProxy("example.com", "corp.example"));
    assert.ok(!bypassProxy("notcorp.example", "corp.example"));
    assert.ok(!bypassProxy("example.com", undefined));
});

// 4. resolver notes
const envOf = (
    probe: Parameters<ResolveEnv["probe"]>[0] extends string
        ? import("../toolchain/version").Probe
        : never,
): ResolveEnv => ({
    probe: async () => probe,
    findOnPath: async () => "/usr/bin/kigumi",
    realpath: async (p) => p,
    installed: async () => [],
});
const input = {
    trusted: true,
    serverPath: "",
    mode: "auto" as const,
    version: "latest",
};

test("auto does not take a PATH binary whose probe was denied or timed out", async () => {
    for (const kind of ["denied", "timeout"] as const) {
        const r = await resolve(input, envOf({ kind }));
        assert.equal(r.kind, "install");
        assert.match(
            r.kind === "install" ? (r.note ?? "") : "",
            /\/usr\/bin\/kigumi was ignored/,
        );
    }
    const unknown = await resolve(
        { ...input, modCompat: "0.1" },
        envOf({ kind: "unknown" }),
    );
    assert.ok(unknown.kind === "install" && /mod\.kg/.test(unknown.note ?? ""));
    const fine = await resolve(input, envOf({ kind: "unknown" }));
    assert.equal(fine.kind, "binary");
});

test("excluded builds are not picked automatically", async () => {
    const mk = (c: string, t: string) => ({
        id: `${t.slice(0, 10)}-${c.slice(0, 12)}`,
        dir: "/s",
        bin: `/s/${c}`,
        commit: c,
        commitTime: t,
        compat: "0.1",
        lastUsedAt: t,
    });
    const a = mk(h("aaaa"), "2026-12-14T00:00:00Z");
    const b = mk(h("bbbb"), "2026-12-16T00:00:00Z");
    const env: ResolveEnv = {
        probe: async () => ({ kind: "missing" }),
        findOnPath: async () => undefined,
        realpath: async (p) => p,
        installed: async () => [a, b],
    };
    const r = await resolve(
        { ...input, mode: "managed", excluded: [b.id] },
        env,
    );
    assert.ok(r.kind === "binary" && r.command === a.bin);
    const none = await resolve(
        { ...input, mode: "managed", excluded: [a.id, b.id] },
        env,
    );
    assert.equal(none.kind, "install");
});

// 6 (lock). A lock whose owner died is taken over at once
test("a lock left by a dead process does not block an install", async () => {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), "kigumi-r2-"));
    const store = new Store(path.join(root, "toolchains"), platform);
    const srv = await startServer(
        [{ commit: h("bbbb2222"), commitTime: "2026-12-16T10:00:00Z" }],
        platform,
    );
    try {
        const { index } = await loadIndex(
            srv.index([], platform),
            undefined,
            testGet,
        );
        const build = index.builds[0];
        const manifest = await loadManifest(build, testGet);
        await fs.mkdir(path.join(root, "toolchains"), { recursive: true });
        await fs.writeFile(
            path.join(root, "toolchains", ".lock-2026-12-16-bbbb2222bbbb"),
            "999999999",
        );
        const start = Date.now();
        await store.install({ build, manifest, platform, get: testGet });
        assert.ok(Date.now() - start < 5000);
    } finally {
        await srv.close();
        await fs.rm(root, { recursive: true, force: true });
    }
});

// 5. packaging guard
test("the packaging guard refuses a symlinked node_modules and a stray cwd", async () => {
    const dir = await fs.mkdtemp(path.join(os.tmpdir(), "kigumi-guard-"));
    try {
        const pkg = path.join(dir, "editors", "vscode");
        await fs.mkdir(pkg, { recursive: true });
        assert.deepEqual(checkEnv(pkg, {}), []);
        assert.deepEqual(checkEnv(pkg, { INIT_CWD: pkg }), []);
        assert.deepEqual(checkEnv(pkg, { INIT_CWD: dir }), []);
        assert.equal(checkEnv(pkg, { INIT_CWD: os.tmpdir() }).length, 1);
        await fs.mkdir(path.join(dir, "real"));
        await fs.symlink(
            path.join(dir, "real"),
            path.join(pkg, "node_modules"),
        );
        assert.match(checkEnv(pkg, {})[0], /symlink/);
    } finally {
        await fs.rm(dir, { recursive: true, force: true });
    }
});
