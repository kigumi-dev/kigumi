import * as assert from "node:assert/strict";
import { test } from "node:test";
import {
    filterChannel,
    isRollback,
    loadIndex,
    parseIndex,
    parseManifest,
    pickLatest,
    pickPin,
} from "../toolchain/index";
import { CancelledError, isCancelled } from "../toolchain/errors";
import { h, startServer, testGet } from "./fixtures";

const linux = { os: "linux", arch: "amd64" };

function idx(builds: object[]): string {
    return JSON.stringify({ formatVersion: 1, builds, extra: true });
}

const b = (commit: string, time: string, extra: object = {}) => ({
    commit,
    commitTime: time,
    manifestUrl: `https://x/${commit}.json`,
    manifestSha256: "0".repeat(64),
    unknownField: 1,
    ...extra,
});

test("loadIndex preserves cancellation when fetch is aborted", async () => {
    const cancelled = new CancelledError("request cancelled");
    await assert.rejects(
        loadIndex(
            "https://example.invalid/index.json",
            undefined,
            async () => {
                throw cancelled;
            },
        ),
        (err: unknown) =>
            err instanceof Error &&
            err.cause === cancelled &&
            isCancelled(err),
    );
});

test("parseIndex sorts newest first with a hash tie-break and ignores unknown fields", () => {
    const i = parseIndex(
        idx([
            b(h("aaaa1111"), "2026-12-15T00:00:00Z"),
            b(h("bbbb2222"), "2026-12-16T00:00:00Z"),
            b(h("cccc3333"), "2026-12-16T00:00:00Z"),
        ]),
    );
    assert.deepEqual(
        i.builds.map((x) => x.commit),
        [h("cccc3333"), h("bbbb2222"), h("aaaa1111")],
    );
});

test("parseIndex rejects bad input", () => {
    assert.throws(() => parseIndex("{"), /invalid JSON/);
    assert.throws(
        () => parseIndex('{"formatVersion":9,"builds":[]}'),
        /formatVersion/,
    );
    assert.throws(() => parseIndex('{"formatVersion":1}'), /builds/);
    assert.throws(
        () =>
            parseIndex(
                idx([
                    {
                        commit: h("aaaa"),
                        commitTime: "nope",
                        manifestUrl: "https://x/m.json",
                        manifestSha256: "0".repeat(64),
                    },
                ]),
            ),
        /commitTime/,
    );
});

test("parseManifest", () => {
    const m = parseManifest(
        JSON.stringify({
            formatVersion: 2,
            commit: h("abcd1234").toUpperCase(),
            commitTime: "2026-12-16T00:00:00Z",
            compat: "0.1",
            assets: [
                {
                    name: "a.tar.gz",
                    sha256: "AB".repeat(32),
                    size: 3,
                    unpackedSize: 9,
                },
            ],
        }),
    );
    assert.equal(m.commit, h("abcd1234"));
    assert.equal(m.assets[0].sha256, "ab".repeat(32));
    assert.throws(() => parseManifest('{"formatVersion":1}'), /formatVersion/);
});

test("pickLatest honors platform, channel and compat", () => {
    const i = parseIndex(
        idx([
            b(h("aaaa1111"), "2026-12-14T00:00:00Z", {
                compat: "0.1",
                tag: "v0.1.0",
            }),
            b(h("bbbb2222"), "2026-12-15T00:00:00Z", { compat: "0.1" }),
            b(h("cccc3333"), "2026-12-16T00:00:00Z", { compat: "0.2" }),
            b(h("dddd4444"), "2026-12-17T00:00:00Z", {
                compat: "0.2",
                platforms: ["darwin/arm64"],
            }),
        ]),
    );
    assert.equal(
        pickLatest(i, { channel: "builds", platform: linux }).build?.commit,
        h("cccc3333"),
    );
    const compat = pickLatest(i, {
        channel: "builds",
        platform: linux,
        compat: "0.1",
    });
    assert.equal(compat.build?.commit, h("cccc3333"));
    assert.equal(compat.headIncompatible, false);
    const rel = pickLatest(i, { channel: "releases", platform: linux });
    assert.equal(rel.build?.commit, h("aaaa1111"));
    assert.equal(filterChannel(i.builds, "releases").length, 1);
    const darwin = { os: "darwin", arch: "arm64" };
    assert.equal(
        pickLatest(i, { channel: "builds", platform: darwin }).build?.commit,
        h("dddd4444"),
    );
    assert.equal(
        pickLatest(i, { channel: "builds", platform: linux, compat: "9" })
            .build,
        undefined,
    );
});

test("pickPin resolves abbreviations and reports ambiguity", () => {
    const i = parseIndex(
        idx([
            b(h("aaaa1111"), "2026-12-14T00:00:00Z"),
            b(h("aaaa2222"), "2026-12-15T00:00:00Z"),
            b(h("bbbb2222"), "2026-12-16T00:00:00Z"),
        ]),
    );
    assert.equal(pickPin(i, "bbbb").kind, "found");
    assert.equal(pickPin(i, "aaaa").kind, "ambiguous");
    assert.equal(pickPin(i, "aaaa1").kind, "found");
    assert.equal(pickPin(i, "eeee").kind, "none");
});

test("isRollback compares the head with the last seen head", () => {
    const old = { commit: "a", commitTime: "2026-12-15T00:00:00Z" };
    const now = { commit: "b", commitTime: "2026-12-16T00:00:00Z" };
    assert.ok(isRollback(old, now));
    assert.ok(!isRollback(now, old));
    assert.ok(!isRollback(now, now));
    assert.ok(!isRollback(now, undefined));
});

test("loadIndex caches by ETag and falls back to the cache offline", async () => {
    const srv = await startServer(
        [{ commit: h("aaaa1111aaaa"), commitTime: "2026-12-16T00:00:00Z" }],
        linux,
    );
    try {
        const first = await loadIndex(srv.index([], linux), undefined, testGet);
        assert.ok(first.cache.etag);
        const second = await loadIndex(
            srv.index([], linux),
            first.cache,
            testGet,
        );
        assert.ok(!second.stale);
        assert.equal(second.index.builds.length, 1);
        assert.ok(srv.hits.length === 2);
        const url = srv.index([], linux);
        await srv.close();
        const offline = await loadIndex(url, first.cache, testGet);
        assert.ok(offline.stale);
        assert.equal(offline.index.builds.length, 1);
        await assert.rejects(
            loadIndex(url, undefined, testGet),
            /could not fetch/,
        );
    } finally {
        await srv.close().catch(() => {});
    }
});
