import * as assert from "node:assert/strict";
import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";
import { test } from "node:test";
import { findOnPath } from "../toolchain/pathenv";
import { publishPackage } from "../toolchain/store_publish";

test("a failed final rename restores the previous package", async (t) => {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), "publish-rollback-"));
    t.after(() => fs.rm(root, { recursive: true, force: true }));
    const target = path.join(root, "installed");
    const pkg = path.join(root, "staging");
    await fs.mkdir(target);
    await fs.mkdir(pkg);
    await fs.writeFile(path.join(target, "kigumi"), "previous");
    await fs.writeFile(path.join(pkg, "kigumi"), "next");
    await assert.rejects(
        publishPackage(pkg, target, {
            ...fs,
            rename: async (from, to) => {
                if (from === pkg) throw new Error("rename failed");
                await fs.rename(from, to);
            },
        }),
        /rename failed/,
    );
    assert.equal(
        await fs.readFile(path.join(target, "kigumi"), "utf8"),
        "previous",
    );
    assert.deepEqual((await fs.readdir(root)).sort(), ["installed", "staging"]);
});

test("Windows tool lookup accepts names with or without an exe suffix", async (t) => {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), "tool-path-"));
    t.after(() => fs.rm(root, { recursive: true, force: true }));
    const executable = path.join(root, "go.exe");
    await fs.writeFile(executable, "");
    assert.equal(await findOnPath("go", root, true), executable);
    assert.equal(await findOnPath("go.exe", root, true), executable);
});
