import * as assert from "node:assert/strict";
import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";
import { test } from "node:test";
import { findOnPath } from "../toolchain/pathenv";
import { Store } from "../toolchain/store";
import { publishPackage } from "../toolchain/store_publish";

const platform = {
    os: process.platform === "win32" ? "windows" : "linux",
    arch: "amd64",
};
const buildName = "2026-12-16-bbbb2222bbbb";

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

test("a failed restore keeps the backup and cleanStaging restores it", async (t) => {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), "publish-restore-"));
    t.after(() => fs.rm(root, { recursive: true, force: true }));
    const target = path.join(root, buildName);
    const pkg = path.join(root, "new-package");
    await fs.mkdir(target);
    await fs.mkdir(pkg);
    await fs.writeFile(path.join(target, "kigumi"), "previous");
    await fs.writeFile(path.join(pkg, "kigumi"), "next");
    await assert.rejects(
        publishPackage(pkg, target, {
            ...fs,
            rename: async (from, to) => {
                if (from === pkg) throw new Error("install rename failed");
                if (String(from).startsWith(path.join(root, ".recovery-"))) {
                    throw new Error("restore failed");
                }
                await fs.rename(from, to);
            },
        }),
        /previous package remains at/,
    );
    const names = await fs.readdir(root);
    const backupName = names.find((n) => n.startsWith(".recovery-"));
    assert.ok(backupName);
    await assert.rejects(fs.lstat(target), { code: "ENOENT" });
    assert.equal(
        await fs.readFile(path.join(root, backupName, "kigumi"), "utf8"),
        "previous",
    );
    const store = new Store(root, platform);
    await store.cleanStaging();
    assert.equal(
        await fs.readFile(path.join(target, "kigumi"), "utf8"),
        "previous",
    );
    assert.ok(
        !(await fs.readdir(root)).some((n) => n.startsWith(".recovery-")),
    );
});

test("a backup cleanup failure is reported and cleanStaging removes the backup", async (t) => {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), "publish-cleanup-"));
    t.after(() => fs.rm(root, { recursive: true, force: true }));
    const target = path.join(root, buildName);
    const pkg = path.join(root, "new-package");
    await fs.mkdir(target);
    await fs.mkdir(pkg);
    await fs.writeFile(path.join(target, "kigumi"), "previous");
    await fs.writeFile(path.join(pkg, "kigumi"), "next");
    let backup = "";
    await assert.rejects(
        publishPackage(pkg, target, {
            ...fs,
            rm: async (p, options) => {
                if (String(p).includes(".recovery-")) {
                    backup = String(p);
                    throw new Error("rm busy");
                }
                return fs.rm(p, options);
            },
        }),
        /could not remove the previous package backup/,
    );
    assert.equal(
        await fs.readFile(path.join(target, "kigumi"), "utf8"),
        "next",
    );
    assert.equal(
        await fs.readFile(path.join(backup, "kigumi"), "utf8"),
        "previous",
    );
    const store = new Store(root, platform);
    await store.cleanStaging();
    assert.deepEqual(await fs.readdir(root), [buildName]);
});

test("cleanStaging restores and removes recovery directories safely", async (t) => {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), "publish-recovery-"));
    t.after(() => fs.rm(root, { recursive: true, force: true }));
    const target = path.join(root, buildName);
    const recovery = path.join(root, `.recovery-${buildName}-abcd1234`);
    await fs.mkdir(recovery);
    await fs.writeFile(path.join(recovery, "kigumi"), "previous");
    const store = new Store(root, platform);
    await store.cleanStaging();
    assert.equal(
        await fs.readFile(path.join(target, "kigumi"), "utf8"),
        "previous",
    );
    assert.deepEqual(await fs.readdir(root), [buildName]);
    const extra = path.join(root, `.recovery-${buildName}-deadbeef`);
    await fs.mkdir(extra);
    await fs.writeFile(path.join(extra, "kigumi"), "stale");
    await store.cleanStaging();
    assert.deepEqual(await fs.readdir(root), [buildName]);
});

test("cleanStaging leaves recovery backup while the target lock is live", async (t) => {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), "publish-locked-"));
    t.after(() => fs.rm(root, { recursive: true, force: true }));
    const target = path.join(root, buildName);
    const recovery = path.join(root, `.recovery-${buildName}-abcd1234`);
    const lock = path.join(root, `.lock-${buildName}`);
    await fs.mkdir(recovery);
    await fs.writeFile(path.join(recovery, "kigumi"), "previous");
    await fs.writeFile(lock, `${process.pid}:live`);
    const store = new Store(root, platform);
    await store.cleanStaging();
    await assert.rejects(fs.lstat(target), { code: "ENOENT" });
    assert.equal(
        await fs.readFile(path.join(recovery, "kigumi"), "utf8"),
        "previous",
    );
    await fs.rm(lock);
    await store.cleanStaging();
    assert.equal(
        await fs.readFile(path.join(target, "kigumi"), "utf8"),
        "previous",
    );
    assert.ok(
        !(await fs.readdir(root)).some((n) => n.startsWith(".recovery-")),
    );
});

test("Windows tool lookup accepts names with or without an exe suffix", async (t) => {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), "tool-path-"));
    t.after(() => fs.rm(root, { recursive: true, force: true }));
    const executable = path.join(root, "go.exe");
    await fs.writeFile(executable, "");
    assert.equal(await findOnPath("go", root, true), executable);
    assert.equal(await findOnPath("go.exe", root, true), executable);
});
