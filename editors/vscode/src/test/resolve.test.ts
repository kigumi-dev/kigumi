import * as assert from "node:assert/strict";
import { test } from "node:test";
import {
    type Mode,
    type Resolution,
    type ResolveEnv,
    type ResolveInput,
    resolve,
} from "../toolchain/resolve";
import type { InstalledBuild } from "../toolchain/store";
import type { Probe } from "../toolchain/version";

const probeOf = (commit: string, compat = "0.1"): Probe => ({
    kind: "ok",
    info: {
        commit,
        commitTime: "2026-12-16T00:00:00Z",
        dirty: false,
        compat,
        display: commit.slice(0, 12),
    },
});

const installedBuild = (
    commit: string,
    time: string,
    compat = "0.1",
): InstalledBuild => ({
    id: `${time.slice(0, 10)}-${commit.slice(0, 12)}`,
    dir: `/store/${commit}`,
    bin: `/store/${commit}/kigumi`,
    commit,
    commitTime: time,
    compat,
    lastUsedAt: time,
});

function mkEnv(opts: {
    onPath?: string;
    probes?: Record<string, Probe>;
    real?: Record<string, string>;
    installed?: InstalledBuild[];
}): ResolveEnv {
    return {
        probe: async (c) => opts.probes?.[c] ?? { kind: "missing" },
        findOnPath: async () => opts.onPath,
        realpath: async (p) => opts.real?.[p] ?? p,
        installed: async () => opts.installed ?? [],
    };
}

const base: ResolveInput = {
    trusted: true,
    serverPath: "",
    mode: "auto",
    version: "latest",
};

const run = (
    input: Partial<ResolveInput>,
    env: ResolveEnv,
): Promise<Resolution> => resolve({ ...base, ...input }, env);

const abc = installedBuild("abc1230000000000", "2026-12-14T00:00:00Z");
const def = installedBuild("def4560000000000", "2026-12-16T00:00:00Z", "0.2");

test("explicit serverPath wins over everything", async () => {
    const env = mkEnv({
        onPath: "/usr/bin/kigumi",
        probes: {
            "/opt/k": probeOf("1111aaaa"),
            "/usr/bin/kigumi": probeOf("2222bbbb"),
        },
        installed: [abc],
    });
    for (const mode of ["auto", "managed", "path"] as Mode[]) {
        const r = await run(
            { serverPath: "/opt/k", mode, version: "abc1" },
            env,
        );
        assert.equal(r.kind, "binary");
        assert.equal(r.kind === "binary" && r.command, "/opt/k");
        assert.equal(r.kind === "binary" && r.source, "setting");
    }
});

test("a missing explicit serverPath is an error, not a fallback", async () => {
    const r = await run({ serverPath: "/nope" }, mkEnv({ installed: [abc] }));
    assert.equal(r.kind, "error");
});

test("mode path uses PATH only", async () => {
    const env = mkEnv({
        onPath: "/usr/bin/kigumi",
        probes: { "/usr/bin/kigumi": probeOf("1111aaaa") },
        installed: [abc],
    });
    const r = await run({ mode: "path" }, env);
    assert.ok(r.kind === "binary" && r.source === "path");
    const none = await run({ mode: "path" }, mkEnv({ installed: [abc] }));
    assert.equal(none.kind, "error");
});

test("mode managed ignores PATH and uses the store", async () => {
    const env = mkEnv({
        onPath: "/usr/bin/kigumi",
        probes: { "/usr/bin/kigumi": probeOf("1111aaaa") },
        installed: [abc, def],
    });
    const r = await run({ mode: "managed" }, env);
    assert.ok(
        r.kind === "binary" && r.source === "managed" && r.command === def.bin,
    );
    const cur = await run({ mode: "managed", current: abc.id }, env);
    assert.ok(cur.kind === "binary" && cur.command === abc.bin);
});

test("managed with nothing installed asks for an install", async () => {
    const r = await run({ mode: "managed" }, mkEnv({}));
    assert.equal(r.kind, "install");
});

test("a hash pin picks the installed build or asks to install it", async () => {
    const env = mkEnv({ installed: [abc, def] });
    const hit = await run({ mode: "managed", version: "abc1" }, env);
    assert.ok(hit.kind === "binary" && hit.command === abc.bin);
    const miss = await run({ mode: "managed", version: "9999" }, env);
    assert.ok(miss.kind === "install" && miss.pin === "9999");
    const clash = await run(
        { mode: "managed", version: "abc1" },
        mkEnv({
            installed: [
                abc,
                installedBuild("abc1990000000000", "2026-12-15T00:00:00Z"),
            ],
        }),
    );
    assert.equal(clash.kind, "error");
});

test("an excluded or incompatible pinned build reports an error", async () => {
    const env = mkEnv({ installed: [abc, def] });
    for (const input of [{ excluded: [abc.id] }, { modCompat: "0.2" }]) {
        const r = await run(
            { mode: "managed", version: "abc1", ...input },
            env,
        );
        assert.equal(r.kind, "error");
    }
    const missing = await run(
        { mode: "managed", version: "9999", modCompat: "0.2" },
        env,
    );
    assert.ok(missing.kind === "install" && missing.compat === "0.2");
});

test("auto rejects a PATH build older than the module minimum", async () => {
    const r = await run(
        { modCompat: "0.2" },
        mkEnv({
            onPath: "/usr/bin/kigumi",
            probes: { "/usr/bin/kigumi": probeOf("1111aaaa", "0.1") },
            installed: [def],
        }),
    );
    assert.ok(r.kind === "binary" && r.source === "managed");
});

test("mod.kg compat selects a compatible installed build", async () => {
    const env = mkEnv({ installed: [abc, def] });
    const r = await run({ mode: "managed", modCompat: "0.1" }, env);
    assert.ok(r.kind === "binary" && r.command === def.bin);
    const none = await run({ mode: "managed", modCompat: "0.9" }, env);
    assert.ok(none.kind === "install" && none.compat === "0.9");
});

test("auto accepts a PATH build with no pin", async () => {
    const env = mkEnv({
        onPath: "/usr/bin/kigumi",
        probes: { "/usr/bin/kigumi": probeOf("1111aaaa") },
        installed: [abc],
    });
    const r = await run({}, env);
    assert.ok(r.kind === "binary" && r.source === "path");
});

test("auto accepts a PATH build newer than the mod.kg minimum", async () => {
    const env = mkEnv({
        onPath: "/usr/bin/kigumi",
        probes: { "/usr/bin/kigumi": probeOf("1111aaaa", "0.2") },
        installed: [abc],
    });
    const r = await run({ modCompat: "0.1" }, env);
    assert.ok(r.kind === "binary" && r.source === "path");
});

test("auto uses PATH only when its hash satisfies the pin", async () => {
    const env = mkEnv({
        onPath: "/usr/bin/kigumi",
        probes: { "/usr/bin/kigumi": probeOf("1111aaaa22223333") },
        installed: [abc],
    });
    const match = await run({ version: "1111" }, env);
    assert.ok(match.kind === "binary" && match.source === "path");
    const other = await run({ version: "abc1" }, env);
    assert.ok(other.kind === "binary" && other.source === "managed");
    const absent = await run({ version: "7777" }, env);
    assert.equal(absent.kind, "install");
});

test("an unknown-version PATH build is used only without a pin", async () => {
    const env = mkEnv({
        onPath: "/usr/bin/kigumi",
        probes: { "/usr/bin/kigumi": { kind: "unknown" } },
        installed: [abc],
    });
    assert.ok((await run({}, env)).kind === "binary");
    const pinned = await run({ version: "abc1" }, env);
    assert.ok(pinned.kind === "binary" && pinned.source === "managed");
});

test("auto with nothing anywhere asks for an install", async () => {
    assert.equal((await run({}, mkEnv({}))).kind, "install");
    const dead = mkEnv({ onPath: "/usr/bin/kigumi" });
    assert.equal((await run({}, dead)).kind, "install");
});

test("a PATH binary under /nix/store is external", async () => {
    const env = mkEnv({
        onPath: "/run/current-system/sw/bin/kigumi",
        probes: { "/run/current-system/sw/bin/kigumi": probeOf("1111aaaa") },
        real: {
            "/run/current-system/sw/bin/kigumi":
                "/nix/store/xyz-kigumi/bin/kigumi",
        },
    });
    const r = await run({}, env);
    assert.ok(r.kind === "binary" && r.external && r.source === "path");
    const plain = await run(
        {},
        mkEnv({
            onPath: "/usr/bin/kigumi",
            probes: { "/usr/bin/kigumi": probeOf("1111aaaa") },
        }),
    );
    assert.ok(plain.kind === "binary" && !plain.external);
});

test("an untrusted workspace ignores serverPath and mod.kg but still uses PATH and the store", async () => {
    const env = mkEnv({
        onPath: "/usr/bin/kigumi",
        probes: {
            "/opt/k": probeOf("1111aaaa"),
            "/usr/bin/kigumi": probeOf("2222bbbb", "0.2"),
        },
        installed: [abc],
    });
    const r = await run(
        { trusted: false, serverPath: "/opt/k", modCompat: "0.1" },
        env,
    );
    assert.ok(r.kind === "binary" && r.command === "/usr/bin/kigumi");
    const managed = await run(
        { trusted: false, serverPath: "/opt/k", mode: "managed" },
        env,
    );
    assert.ok(managed.kind === "binary" && managed.source === "managed");
});
