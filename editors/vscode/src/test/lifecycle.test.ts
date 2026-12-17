import * as assert from "node:assert/strict";
import { test } from "node:test";
import { ServerController } from "../toolchain/controller";
import { switchBuild } from "../toolchain/switch";
import { type Probe, verifyBuildVersion } from "../toolchain/version";
import { h } from "./fixtures";

test("a hung initialization times out and a fresh client can start", async () => {
    let created = 0;
    let disposed = 0;
    const logs: string[] = [];
    const controller = new ServerController({
        resolve: async () => "bin",
        create: () => ({
            start:
                ++created === 1
                    ? () => new Promise<void>(() => {})
                    : async () => {},
            stop: async () => {},
            dispose: () => {
                disposed++;
            },
        }),
        log: (message) => logs.push(message),
        startTimeoutMs: 10,
    });
    assert.equal(await controller.start(), false);
    assert.equal(disposed, 1);
    assert.ok(logs.some((m) => m.includes("timed out")));
    assert.equal(await controller.restart(), true);
    await controller.close();
    assert.equal(disposed, 2);
});

test("closing cancels initialization and rejects late restarts", async () => {
    let notify!: () => void;
    const started = new Promise<void>((resolve) => {
        notify = resolve;
    });
    let created = 0;
    let disposed = 0;
    const controller = new ServerController({
        resolve: async () => "bin",
        create: () => {
            created++;
            return {
                start: () => {
                    notify();
                    return new Promise<void>(() => {});
                },
                stop: async () => {},
                dispose: () => {
                    disposed++;
                },
            };
        },
        log: () => {},
    });
    const start = controller.start();
    await started;
    await controller.close();
    assert.equal(await start, false);
    assert.equal(await controller.restart(), false);
    assert.equal(await controller.start(), false);
    assert.equal(created, 1);
    assert.equal(disposed, 1);
    assert.equal(controller.running, false);
});

test("closing during resolution never creates a client", async () => {
    let finish!: (bin: string) => void;
    const resolved = new Promise<string>((resolve) => {
        finish = resolve;
    });
    let resolving!: () => void;
    const ready = new Promise<void>((resolve) => {
        resolving = resolve;
    });
    const controller = new ServerController({
        resolve: () => {
            resolving();
            return resolved;
        },
        create: () => {
            throw new Error("must not create after closing");
        },
        log: () => {},
    });
    const start = controller.start();
    await ready;
    const closed = controller.close();
    finish("bin");
    assert.equal(await start, false);
    await closed;
});

test("a rejected restart restores the previous build", async () => {
    let current: string | undefined = "old";
    const skipped: string[] = [];
    let restarts = 0;
    const result = await switchBuild(
        {
            setCurrent: async (id) => {
                current = id;
            },
            setPrevious: async () => {},
            skip: async (id) => {
                skipped.push(id);
            },
            restart: async () => {
                if (++restarts === 1) {
                    throw new Error("resolution failed");
                }
                return true;
            },
        },
        "old",
        "new",
    );
    assert.deepEqual(result, { ok: false, recovered: true });
    assert.equal(current, "old");
    assert.deepEqual(skipped, ["new"]);
});

test("managed installs verify full commit, time, cleanliness and compatibility", () => {
    const build = {
        commit: h("aaaa1111"),
        commitTime: "2026-12-16T00:00:00Z",
        compat: "0.1",
    };
    const info = { ...build, dirty: false, display: "build" };
    assert.doesNotThrow(() => verifyBuildVersion({ kind: "ok", info }, build));
    for (const changes of [
        { commit: build.commit.slice(0, 12) },
        { commit: h("bbbb2222") },
        { commitTime: undefined },
        { commitTime: "2026-12-15T00:00:00Z" },
        { dirty: true },
        { compat: undefined },
        { compat: "0.2" },
    ]) {
        const probe: Probe = { kind: "ok", info: { ...info, ...changes } };
        assert.throws(() => verifyBuildVersion(probe, build), /clean build/);
    }
});
