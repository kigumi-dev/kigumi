import assert from "node:assert/strict";
import * as os from "node:os";
import * as path from "node:path";
import test from "node:test";
import { currentPlatform } from "../toolchain/platform";
import { sourceEnvironment } from "../toolchain/source_environment";

test("source builds isolate Go state and compile for the current host", () => {
    const work = path.join(os.tmpdir(), "kg-source-work");
    const cache = path.join(os.tmpdir(), "kg-source-cache");
    const inherited = {
        PATH: process.env.PATH,
        GOOS: "js",
        GOARCH: "wasm",
        GOFLAGS: "-race",
        GOROOT: "/other/go",
        GOAMD64: "v4",
        GOEXPERIMENT: "other",
        GOTOOLCHAIN: "auto",
        GOENV: "/other/settings",
        GOWORK: "/other/go.work",
        GOCACHE: "/other/cache",
        GOMODCACHE: "/other/modules",
        GOPATH: "/other/path",
        GOTMPDIR: "/other/tmp",
        CGO_CFLAGS: "-O0",
        GIT_DIR: "/other/repo",
        GIT_INDEX_FILE: "/other/index",
        GOPROXY: "https://proxy.example.invalid",
    };
    const env = sourceEnvironment(work, cache, inherited);
    assert.equal(env.GOOS, currentPlatform()!.os);
    assert.equal(env.GOARCH, currentPlatform()!.arch);
    assert.equal(env.GOTOOLCHAIN, "local");
    assert.equal(env.GOENV, "off");
    assert.equal(env.GOWORK, "off");
    assert.equal(env.GOFLAGS, "");
    assert.equal(env.CGO_ENABLED, "0");
    assert.equal(env.GOCACHE, path.join(cache, "go-build"));
    assert.equal(env.GOMODCACHE, path.join(cache, "go-mod"));
    assert.equal(env.GOPATH, path.join(cache, "go-path"));
    assert.equal(env.GOTMPDIR, path.join(work, "tmp"));
    for (const name of [
        "GOROOT",
        "GOAMD64",
        "GOEXPERIMENT",
        "CGO_CFLAGS",
        "GIT_DIR",
        "GIT_INDEX_FILE",
    ]) {
        assert.equal(env[name], undefined, name);
    }
    assert.equal(env.GOPROXY, inherited.GOPROXY);
    assert.equal(inherited.GOTOOLCHAIN, "auto");
});
