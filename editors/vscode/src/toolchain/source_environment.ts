import * as os from "node:os";
import * as path from "node:path";
import { currentPlatform } from "./platform";

const inheritedGoOptions = [
    "GOROOT",
    "GOTOOLDIR",
    "GOEXPERIMENT",
    "GO111MODULE",
    "GO_EXTLINK_ENABLED",
    "GO386",
    "GOAMD64",
    "GOARM",
    "GOARM64",
    "GOMIPS",
    "GOMIPS64",
    "GOPPC64",
    "GORISCV64",
    "GOWASM",
];

export function sourceEnvironment(
    workDir: string,
    cacheRoot: string,
    inherited: NodeJS.ProcessEnv,
): NodeJS.ProcessEnv {
    const platform = currentPlatform();
    if (!platform)
        throw new Error("source builds do not support this host platform");
    const env: NodeJS.ProcessEnv = Object.fromEntries(
        Object.entries(inherited).map(([key, value]) => [
            process.platform === "win32" ? key.toUpperCase() : key,
            value,
        ]),
    );
    for (const key of Object.keys(env)) {
        if (key.startsWith("GIT_") || key.startsWith("CGO_")) delete env[key];
    }
    for (const key of inheritedGoOptions) delete env[key];
    env.PATH = (env.PATH ?? "")
        .split(path.delimiter)
        .filter(Boolean)
        .map((dir) => path.resolve(dir))
        .join(path.delimiter);
    return {
        ...env,
        GIT_CONFIG_NOSYSTEM: "1",
        GIT_CONFIG_GLOBAL: os.devNull,
        GIT_TERMINAL_PROMPT: "0",
        GOENV: "off",
        GOTOOLCHAIN: "local",
        GOWORK: "off",
        GOFLAGS: "",
        GOOS: platform.os,
        GOARCH: platform.arch,
        CGO_ENABLED: "0",
        GOCACHE: path.join(cacheRoot, "go-build"),
        GOMODCACHE: path.join(cacheRoot, "go-mod"),
        GOPATH: path.join(cacheRoot, "go-path"),
        GOTMPDIR: path.join(workDir, "tmp"),
        TMPDIR: path.join(workDir, "tmp"),
        TMP: path.join(workDir, "tmp"),
        TEMP: path.join(workDir, "tmp"),
    };
}
