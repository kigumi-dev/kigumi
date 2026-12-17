import * as assert from "node:assert/strict";
import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";
import { test } from "node:test";
import { parseIndex } from "../toolchain/index";
import { parseModCompat } from "../toolchain/modkg";
import { findOnPath } from "../toolchain/pathenv";
import { assetName, currentPlatform } from "../toolchain/platform";
import {
    checkIntervalMs,
    decideUpdate,
    dueForCheck,
} from "../toolchain/update";
import { parseVersionJson, parseVersionText } from "../toolchain/version";
import { h } from "./fixtures";

const linux = { os: "linux", arch: "amd64" };
const index = parseIndex(
    JSON.stringify({
        formatVersion: 1,
        builds: [
            {
                commit: h("aaaa1111"),
                commitTime: "2026-12-14T00:00:00Z",
                compat: "0.1",
                manifestUrl: "https://x/m.json",
                manifestSha256: "0".repeat(64),
            },
            {
                commit: h("bbbb2222"),
                commitTime: "2026-12-16T00:00:00Z",
                compat: "0.2",
                manifestUrl: "https://x/m.json",
                manifestSha256: "0".repeat(64),
            },
        ],
    }),
);
const cur = { commit: h("aaaa1111"), commitTime: "2026-12-14T00:00:00Z" };

test("decideUpdate offers a newer build only", () => {
    const base = {
        index,
        channel: "builds" as const,
        platform: linux,
        skipped: [],
    };
    assert.equal(
        decideUpdate({ ...base, current: cur })?.commit,
        h("bbbb2222"),
    );
    assert.equal(
        decideUpdate({
            ...base,
            current: {
                commit: h("bbbb2222"),
                commitTime: "2026-12-16T00:00:00Z",
            },
        }),
        undefined,
    );
    assert.equal(
        decideUpdate({
            ...base,
            current: {
                commit: h("cccc3333"),
                commitTime: "2026-12-16T00:00:00Z",
            },
        }),
        undefined,
    );
});

test("decideUpdate respects skipped builds and mod.kg compat", () => {
    const base = {
        index,
        channel: "builds" as const,
        platform: linux,
        current: cur,
    };
    assert.equal(
        decideUpdate({ ...base, skipped: ["2026-12-16-bbbb22220000"] }),
        undefined,
    );
    assert.equal(
        decideUpdate({ ...base, skipped: [], compat: "0.3" }),
        undefined,
    );
});

test("checks are due after 24 hours", () => {
    assert.ok(dueForCheck(undefined, 0));
    assert.ok(!dueForCheck(1000, 1000 + checkIntervalMs - 1));
    assert.ok(dueForCheck(1000, 1000 + checkIntervalMs));
});

test("mod.kg compat", () => {
    assert.equal(parseModCompat('Module { name: "x", kigumi: "0.1" }'), "0.1");
    assert.equal(parseModCompat("module x"), undefined);
    assert.equal(parseModCompat('kigumi: ""'), undefined);
});

test("version output parsing", () => {
    const j = parseVersionJson(
        '{"commit":"03947a7dcf1a0000","commitTime":"2026-12-16T10:00:00Z","dirty":false,"goVersion":"go1","compat":"0.1","display":"2026-12-16-03947a7dcf1a"}',
    );
    assert.equal(j?.display, "2026-12-16-03947a7dcf1a");
    assert.equal(j?.compat, "0.1");
    assert.equal(parseVersionJson("not json"), undefined);
    assert.equal(parseVersionJson('{"commit":""}'), undefined);
    const t = parseVersionText("kigumi version 0.1.0 03947a7dcf1a dirty\n");
    assert.equal(t?.commit, "03947a7dcf1a");
    assert.ok(t?.dirty);
    assert.equal(parseVersionText("garbage"), undefined);
});

test("platform names", () => {
    assert.deepEqual(currentPlatform("win32", "x64"), {
        os: "windows",
        arch: "amd64",
    });
    assert.deepEqual(currentPlatform("darwin", "arm64"), {
        os: "darwin",
        arch: "arm64",
    });
    assert.equal(currentPlatform("freebsd", "x64"), undefined);
    assert.equal(
        assetName(
            { commit: "03947a7dcf1a0000", commitTime: "2026-12-16T10:00:00Z" },
            linux,
        ),
        "kigumi_20261216-03947a7dcf1a_linux_amd64.tar.gz",
    );
});

test("findOnPath finds an executable and skips directories", async () => {
    if (process.platform === "win32") {
        return;
    }
    const dir = await fs.mkdtemp(path.join(os.tmpdir(), "kigumi-path-"));
    try {
        await fs.mkdir(path.join(dir, "a", "kigumi"), { recursive: true });
        await fs.mkdir(path.join(dir, "b"));
        await fs.writeFile(path.join(dir, "b", "kigumi"), "#!/bin/sh\n", {
            mode: 0o755,
        });
        const p = [path.join(dir, "a"), path.join(dir, "b")].join(
            path.delimiter,
        );
        assert.equal(
            await findOnPath("kigumi", p, false),
            path.join(dir, "b", "kigumi"),
        );
        assert.equal(await findOnPath("nope", p, false), undefined);
    } finally {
        await fs.rm(dir, { recursive: true, force: true });
    }
});
