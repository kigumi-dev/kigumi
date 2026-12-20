import * as assert from "node:assert/strict";
import * as os from "node:os";
import * as path from "node:path";
import { beforeEach, test } from "node:test";
import type * as vscode from "vscode";
import { display } from "../toolchain/buildid";
import { CancelledError } from "../toolchain/errors";
import type { IndexBuild } from "../toolchain/index";
import { ToolchainManager } from "../toolchain/manager";
import type { InstalledBuild } from "../toolchain/store";
import { checkIntervalMs } from "../toolchain/update";
import { h } from "./fixtures";
import { messages, reset, settings, ui } from "./support/vscode";

beforeEach(() => {
    reset();
    settings.set("toolchain.mode", "managed");
});

function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>((done) => {
        resolve = done;
    });
    return { promise, resolve };
}

function build(prefix: string, day: string): IndexBuild & InstalledBuild {
    const identity = {
        commit: h(prefix),
        commitTime: `2026-12-${day}T00:00:00Z`,
    };
    return {
        ...identity,
        id: display(identity),
        dir: `/store/${prefix}`,
        bin: `/store/${prefix}/kigumi`,
        lastUsedAt: identity.commitTime,
        compat: "0.1",
        manifestUrl: "https://example.invalid/manifest.json",
        manifestSha256: "0".repeat(64),
    };
}

const old = build("aaaa1111", "14");
const next = build("bbbb2222", "15");
const newer = build("cccc3333", "16");
const currentKey = "kigumi.toolchain.current";

function harness() {
    const values = new Map<string, unknown>([[currentKey, old.id]]);
    const state = {
        get: (key: string) => values.get(key),
        update: async (key: string, value: unknown) => {
            values.set(key, value);
        },
    };
    const output = { info() {}, debug() {}, warn() {}, error() {}, show() {} };
    let restarts = 0;
    const manager = new ToolchainManager(
        {
            globalStorageUri: {
                fsPath: path.join(os.tmpdir(), "kigumi-manager-unit"),
            },
            globalState: state,
            workspaceState: state,
        } as unknown as vscode.ExtensionContext,
        output as unknown as vscode.LogOutputChannel,
        {
            restart: async () => {
                restarts++;
                await manager.resolve();
                return true;
            },
            stop: async () => {},
        },
    );
    assert.ok(manager.store);
    manager.store.list = async () => [old, next, newer];
    manager.store.touch = async () => {};
    manager.fetchIndex = async () => ({
        index: { builds: [next] },
        stale: false,
        rollback: false,
    });
    return { manager, values, restarts: () => restarts };
}

test("background checks respect off and pins, while manual checks can override off", async (t) => {
    const { manager } = harness();
    t.after(() => manager.dispose());
    let fetched = 0;
    manager.fetchIndex = async () => {
        fetched++;
        return { index: { builds: [] }, stale: false, rollback: false };
    };
    await manager.resolve();
    settings.set("toolchain.autoUpdate", "off");
    await manager.checkForUpdate({ manual: false, force: true });
    assert.equal(fetched, 0);
    await manager.checkForUpdate({ manual: true, force: true });
    assert.equal(fetched, 1);
    settings.set("toolchain.version", old.commit);
    await manager.checkForUpdate({ manual: true, force: true });
    assert.equal(fetched, 1);
});

test("failed and cached update checks do not postpone the next online check", async (t) => {
    const { manager, values } = harness();
    t.after(() => manager.dispose());
    let fetched = 0;
    manager.fetchIndex = async () => {
        fetched++;
        if (fetched === 1) throw new Error("offline");
        return { index: { builds: [] }, stale: fetched === 2, rollback: false };
    };
    await manager.resolve();
    for (let i = 0; i < 3; i++) {
        await manager.checkForUpdate({ manual: false, force: false });
        if (i < 2)
            assert.equal(values.get("kigumi.toolchain.lastCheck"), undefined);
    }
    assert.equal(fetched, 3);
    await manager.checkForUpdate({ manual: false, force: false });
    assert.equal(fetched, 3);
});

test("periodic checks stop when the manager is disposed", async (t) => {
    t.mock.timers.enable({ apis: ["setInterval"] });
    const { manager } = harness();
    t.after(() => manager.dispose());
    assert.ok(manager.store);
    manager.store.cleanStaging = async () => {};
    let fetched = 0;
    manager.fetchIndex = async () => {
        fetched++;
        return { index: { builds: [] }, stale: false, rollback: false };
    };
    await manager.resolve();
    await manager.init();
    t.mock.timers.tick(checkIntervalMs);
    await new Promise((resolve) => setImmediate(resolve));
    assert.equal(fetched, 1);
    manager.dispose();
    t.mock.timers.tick(checkIntervalMs);
    await new Promise((resolve) => setImmediate(resolve));
    assert.equal(fetched, 1);
});

test("an old update notification cannot downgrade a newer installed build", async () => {
    const { manager, values } = harness();
    const offered = deferred<void>();
    const choice = deferred<string | undefined>();
    ui.information = async (message) => {
        if (message.includes("is available")) {
            offered.resolve();
            return choice.promise;
        }
        return undefined;
    };
    let installs = 0;
    manager.installBuild = async () => {
        installs++;
        return next;
    };
    await manager.resolve();
    const pending = manager.checkForUpdate({ manual: false, force: true });
    await offered.promise;
    values.set(currentKey, newer.id);
    choice.resolve("Update");
    await pending;
    assert.equal(installs, 0);
    assert.equal(values.get(currentKey), newer.id);
    manager.dispose();
});

test("a pin selected during download prevents switching to the offered update", async () => {
    const { manager, values, restarts } = harness();
    manager.installBuild = async () => {
        settings.set("toolchain.version", old.commit);
        return next;
    };
    await manager.resolve();
    await manager.checkForUpdate({ manual: true, force: true });
    assert.equal(values.get(currentKey), old.id);
    assert.equal(restarts(), 0);
    manager.dispose();
});

test("manual installs share the update exclusion gate", async () => {
    const { manager } = harness();
    const installing = deferred<void>();
    const installed = deferred<InstalledBuild>();
    let installs = 0;
    manager.installBuild = async () => {
        installs++;
        installing.resolve();
        return installed.promise;
    };
    const first = manager.installAndSwitch(next);
    await installing.promise;
    await manager.installAndSwitch(newer);
    installed.resolve(next);
    await first;
    assert.equal(installs, 1);
    assert.ok(messages.some((m) => m.includes("already running")));
    manager.dispose();
});

test("disposing during installation prevents a late restart", async () => {
    const { manager, restarts } = harness();
    manager.installBuild = async () => {
        manager.dispose();
        return next;
    };
    await manager.installAndSwitch(next);
    assert.equal(restarts(), 0);
});

test("source build cancellations are not reported as failures", async () => {
    for (const err of [
        new CancelledError("source build cancelled"),
        Object.assign(new Error("language server start cancelled"), {
            name: "AbortError",
        }),
    ]) {
        reset();
        const { manager } = harness();
        manager.installBuild = async () => {
            throw err;
        };
        await manager.installAndSwitch(next);
        assert.ok(
            !messages.some((m) => m.includes("failed")),
            JSON.stringify(messages),
        );
        manager.dispose();
    }
});

test("a genuine failure mentioning cancellation text is reported", async () => {
    const { manager } = harness();
    manager.installBuild = async () => {
        throw new Error("compiler failed: request cancelled in generated code");
    };
    await manager.installAndSwitch(next);
    assert.ok(
        messages.some(
            (m) =>
                m.includes("install failed") &&
                m.includes("request cancelled in generated code"),
        ),
        JSON.stringify(messages),
    );
    manager.dispose();
});

test("a failed uninstall keeps the current build and reports only failure", async () => {
    const { manager, values, restarts } = harness();
    assert.ok(manager.store);
    manager.store.uninstall = async () => {
        throw new Error("permission denied");
    };
    await manager.resolve();
    await manager.uninstallVersion();
    assert.equal(values.get(currentKey), old.id);
    assert.equal(restarts(), 1);
    assert.ok(messages.some((m) => m.includes("permission denied")));
    assert.ok(!messages.some((m) => m.includes("removed")));
    manager.dispose();
});
