import * as assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";
import { Readable } from "node:stream";
import { test } from "node:test";
import { loadIndex, loadManifest } from "../toolchain/index";
import { assetName, binaryName, currentPlatform } from "../toolchain/platform";
import { Store } from "../toolchain/store";
import { h, makeTarGz } from "./fixtures";

test("release producer metadata can install through the extension", async (t) => {
    const repo = path.resolve(__dirname, "../../../..");
    const dir = await fs.mkdtemp(
        path.join(os.tmpdir(), "kg-release-contract-"),
    );
    t.after(() => fs.rm(dir, { recursive: true, force: true }));
    const platform = currentPlatform();
    assert.ok(platform);
    const build = {
        commit: h("123456789abc"),
        commitTime: "2026-12-15T10:11:12Z",
    };
    const contents = "compiler archive contract fixture";
    const archive = makeTarGz([{ name: binaryName(platform), data: contents }]);
    await fs.writeFile(path.join(dir, assetName(build, platform)), archive);
    const targets = path.join(dir, "targets.txt");
    await fs.writeFile(targets, `${platform.os}/${platform.arch}\n`);
    const manifest = path.join(dir, "manifest.json");
    const index = path.join(dir, "index.json");
    const manifestUrl = "https://example.com/build/manifest.json";
    const run = (...args: string[]) => {
        const result = spawnSync("go", ["run", ".", ...args], {
            cwd: path.join(repo, ".github/scripts/release"),
            env: { ...process.env, GOMAXPROCS: "4" },
            encoding: "utf8",
            timeout: 60_000,
        });
        assert.equal(
            result.status,
            0,
            `${result.error ?? ""}${result.stdout}${result.stderr}`,
        );
    };
    run(
        "toolchain-manifest",
        "--root",
        repo,
        "--dir",
        dir,
        "--out",
        manifest,
        "--commit",
        build.commit,
        "--commit-time",
        build.commitTime,
        "--targets-file",
        targets,
    );
    run(
        "toolchain-index",
        "--manifest",
        manifest,
        "--manifest-url",
        manifestUrl,
        "--out",
        index,
    );
    const files = new Map([
        ["https://example.com/index.json", await fs.readFile(index)],
        [manifestUrl, await fs.readFile(manifest)],
        [`https://example.com/build/${assetName(build, platform)}`, archive],
    ]);
    const get = async (url: string) => {
        const body = files.get(url);
        assert.ok(body, `unexpected request: ${url}`);
        return { status: 200, headers: {}, body: Readable.from([body]) };
    };
    const loaded = await loadIndex(
        "https://example.com/index.json",
        undefined,
        get,
    );
    const selected = loaded.index.builds[0];
    const metadata = await loadManifest(selected, get);
    assert.equal(metadata.assets[0].unpackedSize, Buffer.byteLength(contents));
    const store = new Store(path.join(dir, "store"), platform);
    const installed = await store.install({
        build: selected,
        manifest: metadata,
        platform,
        get,
        verify: async (bin) =>
            assert.equal(await fs.readFile(bin, "utf8"), contents),
    });
    assert.equal(installed.commit, build.commit);
    assert.equal((await store.list()).length, 1);
});
