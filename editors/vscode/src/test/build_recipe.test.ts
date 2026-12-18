import * as assert from "node:assert/strict";
import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";
import { test } from "node:test";
import {
    loadBuildRecipe,
    parseBuildRecipe,
    recipeName,
    resolveBuildStep,
} from "../toolchain/build_recipe";

const recipe = {
    formatVersion: 1,
    tools: ["go"],
    steps: [{ tool: "go", args: ["build", "-o", "${output}", "."] }],
};

test("the checked-in recipe builds without changing the installed Go toolchain", async () => {
    const repo = path.resolve(__dirname, "../../../..");
    const r = await loadBuildRecipe(repo);
    assert.deepEqual(r.tools, ["go"]);
    assert.equal(r.steps.length, 1);
    assert.ok(r.steps[0].args.includes("-buildvcs=true"));
    assert.ok(r.steps[0].args.includes("-mod=readonly"));
    assert.equal(r.steps[0].env?.CGO_ENABLED, "0");
});

test("a recipe expands paths as single arguments and supports multiple tools and steps", () => {
    const root = path.join(os.tmpdir(), "source build with spaces");
    const context = {
        source: path.join(root, "src"),
        work: path.join(root, "work"),
        cache: path.join(root, "cache"),
        output: path.join(root, "out", "kigumi"),
        os: "linux",
        arch: "arm64",
    };
    const r = parseBuildRecipe(
        JSON.stringify({
            formatVersion: 1,
            tools: ["cmake", "ninja"],
            steps: [
                {
                    tool: "cmake",
                    args: ["-S", "${source}", "-B", "${work}/build"],
                },
                {
                    tool: "ninja",
                    args: ["--output=${output}"],
                    cwd: "${work}/build",
                    env: { TARGET: "${os}/${arch}" },
                },
            ],
        }),
    );
    const first = resolveBuildStep(r.steps[0], context);
    const second = resolveBuildStep(r.steps[1], context);
    assert.deepEqual(first.args, [
        "-S",
        context.source,
        "-B",
        `${context.work}/build`,
    ]);
    assert.equal(first.cwd, context.source);
    assert.deepEqual(second.args, [`--output=${context.output}`]);
    assert.equal(second.cwd, path.join(context.work, "build"));
    assert.equal(second.env.TARGET, "linux/arm64");
});

test("unsupported recipe formats and missing recipes give actionable errors", async (t) => {
    assert.throws(
        () => parseBuildRecipe(JSON.stringify({ ...recipe, formatVersion: 2 })),
        /update the Kigumi extension/,
    );
    const dir = await fs.mkdtemp(path.join(os.tmpdir(), "recipe-missing-"));
    t.after(() => fs.rm(dir, { recursive: true, force: true }));
    await assert.rejects(loadBuildRecipe(dir), /build it manually/);
    await fs.mkdir(path.join(dir, recipeName));
    await assert.rejects(loadBuildRecipe(dir), /regular file/);
});

test("recipes reject undeclared executables and toolchain environment overrides", () => {
    for (const tool of ["../go", "go build", "", "go.exe;rm"]) {
        assert.throws(
            () =>
                parseBuildRecipe(JSON.stringify({ ...recipe, tools: [tool] })),
            /executable names/,
        );
    }
    assert.throws(
        () => parseBuildRecipe(JSON.stringify({ ...recipe, tools: ["git"] })),
        /declared tool/,
    );
    for (const name of [
        "GOTOOLCHAIN",
        "GOCACHE",
        "goenv",
        "Path",
        "GOOS",
        "GOARCH",
    ]) {
        assert.throws(
            () =>
                parseBuildRecipe(
                    JSON.stringify({
                        ...recipe,
                        steps: [
                            { ...recipe.steps[0], env: { [name]: "override" } },
                        ],
                    }),
                ),
            /reserved/,
        );
    }
});

test("recipes reject unknown variables, NUL arguments and working directories outside staging", () => {
    for (const arg of ["${unknown}", "a\0b"]) {
        assert.throws(() =>
            parseBuildRecipe(
                JSON.stringify({
                    ...recipe,
                    steps: [{ tool: "go", args: [arg] }],
                }),
            ),
        );
    }
    const root = path.resolve(os.tmpdir(), "recipe-cwd");
    const context = {
        source: path.join(root, "src"),
        work: path.join(root, "work"),
        cache: root,
        output: root,
        os: "linux",
        arch: "amd64",
    };
    assert.throws(
        () =>
            resolveBuildStep(
                { tool: "go", args: [], cwd: "../outside" },
                context,
            ),
        /cwd must stay/,
    );
});
