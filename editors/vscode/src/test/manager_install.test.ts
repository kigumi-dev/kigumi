import * as assert from "node:assert/strict";
import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";
import { beforeEach, type TestContext, test } from "node:test";
import type * as vscode from "vscode";
import { display } from "../toolchain/buildid";
import { ToolchainManager } from "../toolchain/manager";
import { currentPlatform } from "../toolchain/platform";
import { h, startServer } from "./fixtures";
import { messages, reset, settings, ui } from "./support/vscode";

const build = {
    commit: h("abcd1234"),
    commitTime: "2026-12-15T00:00:00Z",
    compat: "0.1",
};

beforeEach(() => {
    reset();
    settings.set("toolchain.mode", "managed");
});

async function harness(t: TestContext, starts = true) {
    const dir = await fs.mkdtemp(path.join(os.tmpdir(), "kg-install-"));
    t.after(() => fs.rm(dir, { recursive: true, force: true }));
    const values = new Map<string, unknown>();
    const state = {
        get: (key: string) => values.get(key),
        update: async (key: string, value: unknown) => {
            values.set(key, value);
        },
    };
    let restarts = 0;
    const manager = new ToolchainManager(
        {
            globalStorageUri: { fsPath: dir },
            globalState: state,
            workspaceState: state,
        } as unknown as vscode.ExtensionContext,
        {
            info() {},
            debug() {},
            warn() {},
            error() {},
            show() {},
        } as unknown as vscode.LogOutputChannel,
        {
            restart: async () => {
                restarts++;
                return starts;
            },
            stop: async () => {},
        },
        { allowInsecure: true, proxy: undefined },
    );
    t.after(() => manager.dispose());
    return { manager, values, restarts: () => restarts };
}

test(
    "managed installation works without AbortSignal.any",
    { skip: process.platform === "win32" },
    async (t) => {
        const { manager } = await harness(t);
        const platform = currentPlatform();
        assert.ok(platform);
        const script = `#!/bin/sh\necho '${JSON.stringify({ ...build, dirty: false })}'\n`;
        const server = await startServer([{ ...build, script }], platform);
        t.after(() => server.close());
        settings.set("toolchain.indexUrl", `${server.base}/index.json`);
        const original = Object.getOwnPropertyDescriptor(AbortSignal, "any");
        Object.defineProperty(AbortSignal, "any", {
            value: undefined,
            configurable: true,
        });
        t.after(() => {
            if (original) Object.defineProperty(AbortSignal, "any", original);
            else Reflect.deleteProperty(AbortSignal, "any");
        });
        const { index } = await manager.fetchIndex();
        const installed = await manager.installBuild(index.builds[0]);
        assert.equal(installed.id, display(build));
        assert.equal((await manager.store?.list())?.length, 1);
    },
);

test("an initial install prompt cannot bypass a later path-only setting", async (t) => {
    const { manager, restarts } = await harness(t);
    let offered!: () => void;
    const offer = new Promise<void>((resolve) => {
        offered = resolve;
    });
    let choose!: (pick: string) => void;
    const choice = new Promise<string>((resolve) => {
        choose = resolve;
    });
    ui.warning = async () => {
        offered();
        return choice;
    };
    let fetched = 0;
    manager.fetchIndex = async () => {
        fetched++;
        throw new Error("the old prompt must not fetch");
    };
    await manager.resolveForStart();
    await offer;
    settings.set("toolchain.mode", "path");
    choose("Install latest");
    await new Promise((resolve) => setImmediate(resolve));
    assert.equal(fetched, 0);
    assert.equal(restarts(), 0);
});

test("a dismissed initial prompt is not repeated in the same session", async (t) => {
    const { manager } = await harness(t);
    await manager.resolveForStart();
    await new Promise((resolve) => setImmediate(resolve));
    await manager.resolveForStart();
    assert.equal(
        messages.filter((m) => m.includes("no compiler was found")).length,
        1,
    );
});

test(
    "a failed first startup clears the current build and skips it",
    { skip: process.platform === "win32" },
    async (t) => {
        const { manager, values, restarts } = await harness(t, false);
        const platform = currentPlatform();
        assert.ok(platform);
        const script = `#!/bin/sh\necho '${JSON.stringify({ ...build, dirty: false })}'\n`;
        const server = await startServer([{ ...build, script }], platform);
        t.after(() => server.close());
        settings.set("toolchain.indexUrl", `${server.base}/index.json`);
        ui.warning = async () => "Install latest";
        await manager.resolveForStart();
        const deadline = Date.now() + 5_000;
        while (!messages.some((m) => m.includes("failed to start"))) {
            assert.ok(
                Date.now() < deadline,
                JSON.stringify({ messages, restarts: restarts() }),
            );
            await new Promise((resolve) => setTimeout(resolve, 10));
        }
        assert.equal(values.get("kigumi.toolchain.current"), undefined);
        assert.equal(restarts(), 2);
        const resolution = await manager.resolve();
        assert.equal(resolution.kind, "install");
    },
);
