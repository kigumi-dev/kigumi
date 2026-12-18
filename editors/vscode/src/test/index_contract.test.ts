import * as assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";
import { Readable } from "node:stream";
import { type TestContext, test } from "node:test";
import { recipeName } from "../toolchain/build_recipe";
import { loadIndex, loadManifest, pickLatest } from "../toolchain/index";
import type { Get } from "../toolchain/net";
import { assetName, binaryName, currentPlatform } from "../toolchain/platform";
import { Store } from "../toolchain/store";
import { h, makeTarGz } from "./fixtures";

const repo = path.resolve(__dirname, "../../../..");
const commitTime = "2026-12-17T01:02:03Z";
const repository = "https://github.com/kigumi-dev/kigumi.git";
const indexUrl = "https://example.com/index/index.json";

async function temp(t: TestContext): Promise<string> {
    const dir = await fs.mkdtemp(path.join(os.tmpdir(), "kg-index-contract-"));
    t.after(() => fs.rm(dir, { recursive: true, force: true }));
    return dir;
}

function command(
    executable: string,
    args: string[],
    cwd: string,
    env: NodeJS.ProcessEnv = process.env,
): string {
    const result = spawnSync(executable, args, {
        cwd,
        env,
        encoding: "utf8",
        timeout: 60_000,
    });
    assert.equal(
        result.status,
        0,
        `${executable} ${args.join(" ")}: ${result.error ?? ""}${result.stdout}${result.stderr}`,
    );
    return result.stdout.trim();
}

function produce(...args: string[]): void {
    command(
        "go",
        ["run", ".", ...args],
        path.join(repo, ".github/scripts/release"),
        {
            ...process.env,
            GOMAXPROCS: "2",
            GOFLAGS: "-p=1",
            GOTOOLCHAIN: "local",
            GOWORK: "off",
        },
    );
}

async function versionFixture(root: string) {
    const file = path.join("internal", "toolchain", "version", "version.go");
    const source = await fs.readFile(path.join(repo, file), "utf8");
    const compat = /const Toolchain = "([^"\n]+)"/.exec(source)?.[1];
    const release = /const Release = "([^"\n]+)"/.exec(source)?.[1];
    assert.ok(compat);
    assert.ok(release);
    await fs.mkdir(path.dirname(path.join(root, file)), { recursive: true });
    await fs.writeFile(path.join(root, file), source);
    return { compat, release };
}

function responses(files: ReadonlyMap<string, Buffer>) {
    const requests: string[] = [];
    const get: Get = async (url) => {
        requests.push(url);
        const body = files.get(url);
        assert.ok(body, `unexpected request: ${url}`);
        return { status: 200, headers: {}, body: Readable.from([body]) };
    };
    return { get, requests };
}

test("source index producer preserves checkout identity through the extension", async (t) => {
    const dir = await temp(t);
    const checkout = path.join(dir, "checkout");
    const { compat } = await versionFixture(checkout);
    await fs.copyFile(
        path.join(repo, recipeName),
        path.join(checkout, recipeName),
    );
    const env = Object.fromEntries(
        Object.entries(process.env).filter(
            ([name]) => !name.toUpperCase().startsWith("GIT_"),
        ),
    );
    const gitEnv = {
        ...env,
        GIT_CONFIG_GLOBAL: os.devNull,
        GIT_CONFIG_NOSYSTEM: "1",
        GIT_AUTHOR_DATE: commitTime,
        GIT_COMMITTER_DATE: commitTime,
    };
    const git = (...args: string[]) => command("git", args, checkout, gitEnv);
    git("init", "--quiet", "--template=");
    git("add", ".");
    git(
        "-c",
        "user.name=Test",
        "-c",
        "user.email=test@example.invalid",
        "commit",
        "--quiet",
        "-m",
        "fixture",
    );
    const commit = git("rev-parse", "HEAD");
    const indexFile = path.join(dir, "index.json");
    produce("source-index", "--root", checkout, "--out", indexFile);
    assert.equal(git("status", "--porcelain=v1", "--untracked-files=all"), "");

    const body = await fs.readFile(indexFile);
    assert.equal(JSON.parse(body.toString()).formatVersion, 2);
    const { get, requests } = responses(new Map([[indexUrl, body]]));
    const loaded = await loadIndex(indexUrl, undefined, get);
    assert.equal(loaded.stale, false);
    assert.equal(loaded.index.builds.length, 1);
    const selected = loaded.index.builds[0];
    assert.equal(selected.commit, commit);
    assert.equal(selected.commitTime, commitTime);
    assert.equal(selected.compat, compat);
    assert.deepEqual(selected.source, { repository });
    assert.equal(selected.manifestUrl, undefined);
    assert.match(commit, /^[0-9a-f]{40}$/);
    assert.deepEqual(requests, [indexUrl]);
});

test("release metadata installs a legacy tag archive through its published URL", async (t) => {
    const dir = await temp(t);
    const root = path.join(dir, "source");
    const { compat, release } = await versionFixture(root);
    const platform = currentPlatform();
    assert.ok(platform);
    const build = { commit: h("123456789abc"), commitTime };
    const tag = `v${release}`;
    const base = `https://example.com/releases/download/${tag}`;
    const legacyName = `kigumi_${release}_${platform.os}_${platform.arch}.tar.gz`;
    const contents = "legacy release archive contract fixture";
    const archive = makeTarGz([{ name: binaryName(platform), data: contents }]);
    await fs.writeFile(path.join(dir, legacyName), archive);
    const targets = path.join(dir, "targets.txt");
    await fs.writeFile(targets, `${platform.os}/${platform.arch}\n`);
    const manifestFile = path.join(dir, "manifest.json");
    const indexFile = path.join(dir, "index.json");
    const manifestUrl = "https://example.com/index/release-manifest.json";
    produce(
        "toolchain-manifest",
        "--root",
        root,
        "--dir",
        dir,
        "--out",
        manifestFile,
        "--commit",
        build.commit,
        "--commit-time",
        build.commitTime,
        "--tag",
        tag,
        "--targets-file",
        targets,
        "--release-base-url",
        base,
    );
    produce(
        "toolchain-index",
        "--manifest",
        manifestFile,
        "--manifest-url",
        manifestUrl,
        "--out",
        indexFile,
    );
    const archiveUrl = `${base}/${legacyName}`;
    const { get, requests } = responses(
        new Map([
            [indexUrl, await fs.readFile(indexFile)],
            [manifestUrl, await fs.readFile(manifestFile)],
            [archiveUrl, archive],
        ]),
    );
    const loaded = await loadIndex(indexUrl, undefined, get);
    const selected = pickLatest(loaded.index, {
        channel: "releases",
        platform,
    }).build;
    assert.ok(selected);
    assert.equal(selected.tag, tag);
    assert.equal(selected.compat, compat);
    const manifest = await loadManifest(selected, get);
    assert.equal(manifest.assets.length, 1);
    assert.equal(manifest.assets[0].name, assetName(build, platform));
    assert.notEqual(manifest.assets[0].name, legacyName);
    assert.equal(manifest.assets[0].url, archiveUrl);
    assert.equal(manifest.assets[0].unpackedSize, Buffer.byteLength(contents));
    const store = new Store(path.join(dir, "store"), platform);
    const installed = await store.install({
        build: selected,
        manifest,
        platform,
        get,
        verify: async (bin) =>
            assert.equal(await fs.readFile(bin, "utf8"), contents),
    });
    assert.equal(installed.commit, build.commit);
    assert.equal(installed.compat, compat);
    assert.equal(await fs.readFile(installed.bin, "utf8"), contents);
    assert.deepEqual(requests, [indexUrl, manifestUrl, archiveUrl]);
    assert.equal((await store.list()).length, 1);
});
