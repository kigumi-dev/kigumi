import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";
import test, { type TestContext } from "node:test";
import { type BuildRecipe, recipeName } from "../toolchain/build_recipe";
import { findOnPath } from "../toolchain/pathenv";
import { sourceOutputLimit } from "../toolchain/source_output";
import {
    createSourceBuilder,
    type SourceBuildOptions,
} from "../toolchain/source";
import {
    runSourceCommand,
    type SourceRunner,
} from "../toolchain/source_process";

const repository = "https://example.invalid/kigumi.git";
const commitTime = "2026-01-02T03:04:05Z";
const recipe: BuildRecipe = {
    formatVersion: 1,
    tools: ["go"],
    steps: [
        {
            tool: "go",
            args: [
                "build",
                "-mod=readonly",
                "-trimpath",
                "-buildvcs=true",
                "-p",
                "1",
                "-o",
                "${output}",
                ".",
            ],
            env: { CGO_ENABLED: "0" },
        },
    ],
};
const program = `package main
import ("encoding/json"; "os"; "runtime/debug")
func main() {
    info, _ := debug.ReadBuildInfo()
    values := map[string]string{}
    for _, setting := range info.Settings { values[setting.Key] = setting.Value }
    json.NewEncoder(os.Stdout).Encode(values)
}
`;

async function temp(t: TestContext): Promise<string> {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), "kg-source-"));
    t.after(() => fs.rm(root, { recursive: true, force: true }));
    return root;
}

function options(root: string, commit = "a".repeat(40)): SourceBuildOptions {
    return {
        build: { commit, commitTime },
        repository,
        workDir: path.join(root, "work"),
        cacheRoot: path.join(root, "cache"),
        destination: path.join(
            root,
            "package",
            process.platform === "win32" ? "kigumi.exe" : "kigumi",
        ),
    };
}

async function gitFixture(
    t: TestContext,
    source = program,
    buildRecipe: BuildRecipe | null = recipe,
) {
    const git = await findOnPath("git");
    if (!git) {
        t.skip("Git is needed for the local source fixture");
        return undefined;
    }
    const root = await temp(t);
    const repo = path.join(root, "repository");
    await fs.mkdir(repo);
    await fs.writeFile(
        path.join(repo, "go.mod"),
        "module sourcefixture\n\ngo 1.20\n",
    );
    await fs.writeFile(path.join(repo, "main.go"), source);
    if (buildRecipe) {
        await fs.writeFile(
            path.join(repo, recipeName),
            JSON.stringify(buildRecipe),
        );
    }
    const command = (args: string[]) =>
        runSourceCommand({
            command: git,
            args,
            cwd: repo,
            env: {
                ...process.env,
                GIT_CONFIG_GLOBAL: os.devNull,
                GIT_CONFIG_NOSYSTEM: "1",
                GIT_AUTHOR_DATE: commitTime,
                GIT_COMMITTER_DATE: commitTime,
            },
            deadlineAt: Date.now() + 10_000,
        });
    await command(["init", "--quiet", "--template="]);
    await command(["add", "."]);
    await command([
        "-c",
        "user.name=Test",
        "-c",
        "user.email=test@example.invalid",
        "commit",
        "--quiet",
        "-m",
        "fixture",
    ]);
    const commit = (await command(["rev-parse", "HEAD"])).trim();
    const run: SourceRunner = (command) =>
        runSourceCommand({
            ...command,
            args: command.args.map((arg) => (arg === repository ? repo : arg)),
        });
    return { root, repo, command, opts: options(root, commit), run };
}

test(
    "source builds use the exact commit with clean VCS metadata",
    { timeout: 180_000 },
    async (t) => {
        if (!(await findOnPath("go")))
            return t.skip("Go is needed for the source build fixture");
        const fixture = await gitFixture(t);
        if (!fixture) return;
        let output = "";
        const build = createSourceBuilder({ run: fixture.run });
        const result = await build({
            ...fixture.opts,
            onOutput: (text) => {
                output += text;
            },
        });
        const binary = await fs.readFile(fixture.opts.destination);
        assert.equal(
            result.sha256,
            createHash("sha256").update(binary).digest("hex"),
        );
        const settings = JSON.parse(
            await runSourceCommand({
                command: fixture.opts.destination,
                args: [],
                cwd: fixture.root,
                env: process.env,
                deadlineAt: Date.now() + 5000,
            }),
        );
        assert.equal(settings["vcs.revision"], fixture.opts.build.commit);
        assert.equal(settings["vcs.time"], commitTime);
        assert.equal(settings["vcs.modified"], "false");
        assert.equal(settings.CGO_ENABLED, "0");
        assert.match(output, /fetch --depth=1/);
        assert.equal(
            await fs.readFile(
                path.join(fixture.opts.workDir, "build.log"),
                "utf8",
            ),
            output,
        );
    },
);

test("source builds report missing Git before creating a checkout", async (t) => {
    const root = await temp(t);
    const build = createSourceBuilder({ findOnPath: async () => undefined });
    await assert.rejects(build(options(root)), /requires Git on PATH/);
    await assert.rejects(fs.stat(path.join(root, "work")), { code: "ENOENT" });
});

test("source builds report missing recipe tools together", async (t) => {
    const fixture = await gitFixture(t, program, {
        ...recipe,
        tools: ["go", "other-builder"],
    });
    if (!fixture) return;
    const build = createSourceBuilder({
        run: fixture.run,
        findOnPath: (name, env) =>
            name === "git" ? findOnPath(name, env) : Promise.resolve(undefined),
    });
    await assert.rejects(
        build(fixture.opts),
        /requires go, other-builder on PATH/,
    );
    await assert.rejects(fs.stat(fixture.opts.destination), { code: "ENOENT" });
});

test("source builds reject a mismatched commit timestamp before compiling", async (t) => {
    const fixture = await gitFixture(t);
    if (!fixture) return;
    const build = createSourceBuilder({ run: fixture.run });
    await assert.rejects(
        build({
            ...fixture.opts,
            build: {
                ...fixture.opts.build,
                commitTime: "2026-01-03T03:04:05Z",
            },
        }),
        /does not match the requested commit/,
    );
    await assert.rejects(fs.stat(fixture.opts.destination), { code: "ENOENT" });
});

test("source builds reject modified checkout files", async (t) => {
    const fixture = await gitFixture(t);
    if (!fixture) return;
    const run: SourceRunner = async (command) => {
        const output = await fixture.run(command);
        if (command.args.includes("checkout")) {
            await fs.appendFile(path.join(command.cwd, "main.go"), "\n");
        }
        return output;
    };
    await assert.rejects(
        createSourceBuilder({ run })(fixture.opts),
        /modified or untracked/,
    );
});

test("source builds report a missing output instead of raw ENOENT", async (t) => {
    const fixture = await gitFixture(t, program, {
        formatVersion: 1,
        tools: ["node"],
        steps: [{ tool: "node", args: ["-e", ""] }],
    });
    if (!fixture) return;
    const build = createSourceBuilder({
        run: fixture.run,
        findOnPath: (name, env) =>
            name === "node"
                ? Promise.resolve(process.execPath)
                : findOnPath(name, env),
    });
    await assert.rejects(build(fixture.opts), (err: unknown) => {
        assert.equal((err as NodeJS.ErrnoException).code, undefined);
        assert.match(
            (err as Error).message,
            /source build did not produce an executable file/,
        );
        return true;
    });
});

test("source builds require an explicit recipe", async (t) => {
    const fixture = await gitFixture(t, program, null);
    if (!fixture) return;
    await assert.rejects(
        createSourceBuilder({ run: fixture.run })(fixture.opts),
        /recipe|build.*json/i,
    );
    await assert.rejects(fs.stat(fixture.opts.destination), { code: "ENOENT" });
});

test("failed source builds preserve compiler output", async (t) => {
    const fixture = await gitFixture(t);
    if (!fixture) return;
    const run: SourceRunner = (command) =>
        command.args[0] === "build"
            ? runSourceCommand({
                  ...command,
                  command: process.execPath,
                  args: [
                      "-e",
                      'process.stderr.write("compiler failure details"); process.exit(1)',
                  ],
              })
            : fixture.run(command);
    const build = createSourceBuilder({
        run,
        findOnPath: (name, env) =>
            name === "go"
                ? Promise.resolve(process.execPath)
                : findOnPath(name, env),
    });
    await assert.rejects(build(fixture.opts), /compiler failure details/);
    assert.match(
        await fs.readFile(path.join(fixture.opts.workDir, "build.log"), "utf8"),
        /compiler failure details/,
    );
});

test("source builds bound logs and streamed output across recipe steps", async (t) => {
    const fixture = await gitFixture(t, program, {
        formatVersion: 1,
        tools: ["node"],
        steps: [
            {
                tool: "node",
                args: ["-e", 'process.stdout.write("a".repeat(40000))'],
            },
            {
                tool: "node",
                args: ["-e", 'process.stderr.write("🙂".repeat(20000) + "終端 failure"); process.exitCode = 1'],
            },
        ],
    });
    if (!fixture) return;
    let streamed = "";
    const build = createSourceBuilder({
        run: fixture.run,
        findOnPath: (name, env) =>
            name === "node"
                ? Promise.resolve(process.execPath)
                : findOnPath(name, env),
    });
    await assert.rejects(
        build({
            ...fixture.opts,
            onOutput: (text) => {
                streamed += text;
                assert.ok(Buffer.byteLength(streamed) <= sourceOutputLimit);
                assert.ok(!text.includes("�"));
            },
        }),
        /終端 failure$/,
    );
    assert.equal(streamed.split("[build output truncated]").length, 2);
    const bytes = await fs.readFile(path.join(fixture.opts.workDir, "build.log"));
    assert.ok(bytes.length <= sourceOutputLimit);
    const log = new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    assert.ok(log.endsWith("終端 failure"));
    assert.ok(!log.includes("a".repeat(100)));
    await assert.rejects(fs.stat(fixture.opts.destination), { code: "ENOENT" });
});

test("source build cancellation leaves staging cleanup to its caller", async (t) => {
    const fixture = await gitFixture(t);
    if (!fixture) return;
    const controller = new AbortController();
    const run: SourceRunner = async (command) => {
        const output = await fixture.run(command);
        if (command.args.includes("fetch")) controller.abort();
        return output;
    };
    await assert.rejects(
        createSourceBuilder({ run })({
            ...fixture.opts,
            signal: controller.signal,
        }),
        /cancelled/,
    );
    assert.ok(
        (
            await fs.stat(path.join(fixture.opts.workDir, "source"))
        ).isDirectory(),
    );
    await assert.rejects(fs.stat(fixture.opts.destination), { code: "ENOENT" });
});

test("source builds accept only HTTPS and keep outputs outside the checkout", async (t) => {
    const opts = options(await temp(t));
    const build = createSourceBuilder();
    await assert.rejects(
        build({ ...opts, repository: "file:///tmp/repository" }),
        /only https/,
    );
    await assert.rejects(
        build({
            ...opts,
            destination: path.join(opts.workDir, "source", "kigumi"),
        }),
        /outside the source checkout/,
    );
});

test("each pinned commit executes its own recipe without requiring Go", async (t) => {
    const writeStep = (text: string) => ({
        tool: "node",
        args: [
            "-e",
            `require("node:fs").appendFileSync(process.argv[1], ${JSON.stringify(text)})`,
            "${output}",
        ],
    });
    const first: BuildRecipe = {
        formatVersion: 1,
        tools: ["node"],
        steps: [writeStep("first")],
    };
    const second: BuildRecipe = {
        ...first,
        steps: [writeStep("second"), writeStep(" step")],
    };
    const fixture = await gitFixture(t, program, first);
    if (!fixture) return;
    await fs.writeFile(
        path.join(fixture.repo, recipeName),
        JSON.stringify(second),
    );
    await fixture.command(["add", recipeName]);
    await fixture.command([
        "-c",
        "user.name=Test",
        "-c",
        "user.email=test@example.invalid",
        "commit",
        "--quiet",
        "-m",
        "second recipe",
    ]);
    const secondCommit = (await fixture.command(["rev-parse", "HEAD"])).trim();
    const build = createSourceBuilder({
        run: fixture.run,
        findOnPath: (name, env) => {
            assert.notEqual(name, "go");
            return name === "node"
                ? Promise.resolve(process.execPath)
                : findOnPath(name, env);
        },
    });
    for (const [commit, expected] of [
        [fixture.opts.build.commit, "first"],
        [secondCommit, "second step"],
    ]) {
        const opts = options(path.join(fixture.root, commit), commit);
        await build(opts);
        assert.equal(await fs.readFile(opts.destination, "utf8"), expected);
    }
});
