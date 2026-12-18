import * as assert from "node:assert/strict";
import { test } from "node:test";
import {
    loadManifest,
    parseIndex,
    pickLatest,
    pickPin,
} from "../toolchain/index";
import { h } from "./fixtures";

const source = {
    commit: h("aaaa1111"),
    commitTime: "2026-12-18T00:00:00Z",
    compat: "0.1",
    source: { repository: "https://github.com/kigumi-dev/kigumi.git" },
};
const release = {
    commit: h("bbbb2222"),
    commitTime: "2026-12-17T00:00:00Z",
    compat: "0.1",
    tag: "v0.1.0",
    manifestUrl: "https://example.com/manifest.json",
    manifestSha256: "ab".repeat(32),
    platforms: ["linux_amd64"],
};

test("source index selects development recipes and preserves prebuilt release selection", () => {
    const index = parseIndex(
        JSON.stringify({ formatVersion: 2, builds: [release, source] }),
    );
    const platform = { os: "linux", arch: "amd64" };
    assert.equal(
        pickLatest(index, { channel: "builds", platform }).build?.commit,
        source.commit,
    );
    assert.equal(
        pickLatest(index, { channel: "releases", platform }).build?.commit,
        release.commit,
    );
    assert.equal(pickPin(index, "aaaa").kind, "found");
    assert.equal(
        pickLatest(index, {
            channel: "builds",
            platform: { os: "darwin", arch: "arm64" },
        }).build?.commit,
        source.commit,
    );
    assert.equal(
        pickLatest(index, { channel: "builds", platform, compat: "9.0" }).build,
        undefined,
    );
});

test("source index rejects ambiguous installation metadata and incompatible older formats", () => {
    const parse = (builds: object[], formatVersion = 2) =>
        parseIndex(JSON.stringify({ formatVersion, builds }));
    assert.throws(() => parse([source], 1), /formatVersion 2/);
    for (const extra of [
        { tag: "v0.1.0" },
        { platforms: [] },
        { manifestUrl: release.manifestUrl },
        { manifestSha256: release.manifestSha256 },
    ]) {
        assert.throws(
            () => parse([{ ...source, ...extra }]),
            /cannot be mixed/,
        );
    }
    for (const repository of [
        "file:///tmp/repo",
        "git@github.com:kigumi-dev/kigumi.git",
        "https://user:secret@example.com/repo",
        "https://example.com/repo#branch",
        "https://example.com/repo?ref=main",
    ]) {
        assert.throws(() => parse([{ ...source, source: { repository } }]));
    }
    assert.throws(() => parse([source, source]), /duplicate commit/);
    assert.equal(
        parse([release], 1).builds[0].manifestUrl,
        release.manifestUrl,
    );
});

test("source installation never tries to download a binary manifest", async () => {
    await assert.rejects(
        loadManifest(source, async () => {
            throw new Error("unexpected network call");
        }),
        /do not have a binary release manifest/,
    );
});
