import * as assert from "node:assert/strict";
import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";
import { test, type TestContext } from "node:test";
import { installManagedBuild } from "../toolchain/install_managed";
import { binaryName, currentPlatform } from "../toolchain/platform";
import type { buildSource } from "../toolchain/source";
import { Store } from "../toolchain/store";
import { h } from "./fixtures";
import { window } from "./support/vscode";

const platform = currentPlatform()!;
const build = {
    commit: h("abcd1234"),
    commitTime: "2026-12-18T01:00:00Z",
    compat: "0.1",
    source: { repository: "https://github.com/kigumi-dev/kigumi.git" },
};

async function fixture(t: TestContext, compile: typeof buildSource) {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), "kg-build-install-"));
    t.after(() => fs.rm(root, { recursive: true, force: true }));
    return { root, store: new Store(root, platform, compile) };
}

const writeBinary: typeof buildSource = async (opts) => {
    await fs.writeFile(opts.destination, "built compiler");
    return { sha256: "ab".repeat(32) };
};
const verify = async (bin: string) => {
    assert.equal(await fs.readFile(bin, "utf8"), "built compiler");
};

test("source install verifies before publishing, records its origin and reuses a verified binary", async (t) => {
    let builds = 0;
    const { root, store } = await fixture(t, async (opts) => {
        builds++;
        assert.ok(opts.workDir.startsWith(root));
        assert.equal(opts.cacheRoot, path.join(root, ".build-cache"));
        return writeBinary(opts);
    });
    const first = await store.installSource({
        build,
        verify: async (bin) => {
            assert.deepEqual(await store.list(), []);
            await verify(bin);
        },
    });
    const again = await store.installSource({ build, verify });
    assert.equal(again.bin, first.bin);
    assert.equal(builds, 1);
    assert.deepEqual(await fs.readdir(root), [first.id]);
    const metadata = JSON.parse(
        await fs.readFile(path.join(first.dir, "manifest.json"), "utf8"),
    );
    assert.equal(metadata.obtained, "source");
    assert.equal(metadata.url, build.source.repository);
    assert.equal(metadata.compat, build.compat);
});

test("failed source builds leave the previously installed compiler and remove their staging and locks", async (t) => {
    const { root, store } = await fixture(t, async (opts) => {
        if (opts.build.commit !== build.commit)
            throw new Error("go: go.mod requires a newer Go version");
        return writeBinary(opts);
    });
    const installed = await store.installSource({ build, verify });
    await assert.rejects(
        store.installSource({
            build: { ...build, commit: h("efab5678") },
            verify,
        }),
        /requires a newer Go/,
    );
    assert.deepEqual(await fs.readdir(root), [installed.id]);
    assert.equal(await fs.readFile(installed.bin, "utf8"), "built compiler");
});

test("cancellation after compilation does not publish a binary", async (t) => {
    const abort = new AbortController();
    const { root, store } = await fixture(t, async (opts) => {
        const result = await writeBinary(opts);
        abort.abort();
        return result;
    });
    await assert.rejects(
        store.installSource({ build, verify, signal: abort.signal }),
        /abort/i,
    );
    assert.deepEqual(await store.list(), []);
    assert.deepEqual(await fs.readdir(root), []);
});

test("failed identity checks retain an existing package until a replacement passes verification", async (t) => {
    const { root, store } = await fixture(t, writeBinary);
    const installed = await store.installSource({ build, verify });
    await assert.rejects(
        store.installSource({
            build,
            verify: async () => {
                throw new Error("identity mismatch");
            },
        }),
        /identity mismatch/,
    );
    assert.deepEqual(await fs.readdir(root), [installed.id]);
    assert.equal(await fs.readFile(installed.bin, "utf8"), "built compiler");
});

test(
    "managed source installation uses the builder and binary identity verification without HTTP",
    {
        skip: process.platform === "win32",
    },
    async (t) => {
        const { store } = await fixture(t, async (opts) => {
            await fs.writeFile(
                opts.destination,
                `#!/bin/sh\necho '${JSON.stringify({ ...build, dirty: false })}'\n`,
                { mode: 0o755 },
            );
            return { sha256: "ab".repeat(32) };
        });
        const installed = await installManagedBuild(build, {
            store,
            platform,
            signal: new AbortController().signal,
            get: async () => {
                throw new Error("unexpected HTTP download");
            },
            output: { info() {} },
        });
        assert.equal(path.basename(installed.bin), binaryName(platform));
        assert.equal(installed.commit, build.commit);
    },
);

test("cancelling after store publication still prevents the managed install from succeeding", async (t) => {
    const { store } = await fixture(t, writeBinary);
    const original = window.withProgress;
    t.after(() => {
        window.withProgress = original;
    });
    let cancel = () => {};
    window.withProgress = async (_options, run) =>
        run(
            { report() {} },
            {
                isCancellationRequested: false,
                onCancellationRequested: (callback: () => void) => {
                    cancel = callback;
                    return { dispose() {} };
                },
            },
        );
    const install = store.installSource.bind(store);
    store.installSource = async (opts) => {
        const result = await install({ ...opts, verify });
        cancel();
        return result;
    };
    await assert.rejects(
        installManagedBuild(build, {
            store,
            platform,
            signal: new AbortController().signal,
            get: async () => {
                throw new Error("unexpected download");
            },
            output: { info() {} },
        }),
        /abort/i,
    );
    assert.equal((await store.list()).length, 1);
});
