import assert from "node:assert/strict";
import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";
import test from "node:test";
import {
    runSourceCommand,
    type SourceCommand,
} from "../toolchain/source_process";

function node(
    script: string,
    overrides: Partial<SourceCommand> = {},
): SourceCommand {
    return {
        command: process.execPath,
        args: ["-e", script],
        cwd: os.tmpdir(),
        env: process.env,
        deadlineAt: Date.now() + 5000,
        ...overrides,
    };
}

test("source commands return stdout and stream both output channels", async () => {
    let output = "";
    const stdout = await runSourceCommand(
        node(
            'process.stdout.write("result"); process.stderr.write("details")',
            { onOutput: (text) => (output += text) },
        ),
    );
    assert.equal(stdout, "result");
    assert.match(output, /result/);
    assert.match(output, /details/);
});

test("failed source commands keep their compiler diagnostics", async () => {
    await assert.rejects(
        runSourceCommand(
            node(
                'process.stderr.write("compile failed: missing symbol"); process.exitCode = 7',
            ),
        ),
        /exit 7.*\ncompile failed: missing symbol/,
    );
});

test("source commands report a missing executable", async () => {
    await assert.rejects(
        runSourceCommand(
            node("", {
                command: path.join(os.tmpdir(), "kigumi-no-such-source-tool"),
            }),
        ),
        /cannot run kigumi-no-such-source-tool/,
    );
});

test("an already cancelled source command never starts", async (t) => {
    const root = await fs.mkdtemp(path.join(os.tmpdir(), "kg-source-cancel-"));
    t.after(() => fs.rm(root, { recursive: true, force: true }));
    const marker = path.join(root, "started");
    const controller = new AbortController();
    controller.abort();
    await assert.rejects(
        runSourceCommand(
            node(
                `require("node:fs").writeFileSync(${JSON.stringify(marker)}, "started")`,
                { signal: controller.signal },
            ),
        ),
        /cancelled/,
    );
    await assert.rejects(fs.stat(marker), { code: "ENOENT" });
});

test("source command deadlines terminate the process", async () => {
    await assert.rejects(
        runSourceCommand(
            node("setInterval(() => {}, 1000)", {
                deadlineAt: Date.now() + 100,
            }),
        ),
        /timed out/,
    );
});

test(
    "source command cancellation stops its child processes",
    { timeout: 10_000 },
    async () => {
        const controller = new AbortController();
        let output = "";
        const child = 'setInterval(() => process.stdout.write("alive\\n"), 10)';
        const script = `const {spawn} = require("node:child_process");
        spawn(process.execPath, ["-e", ${JSON.stringify(child)}], {stdio: "inherit"});
        setInterval(() => {}, 1000);`;
        await assert.rejects(
            runSourceCommand(
                node(script, {
                    signal: controller.signal,
                    onOutput: (text) => {
                        output += text;
                        if (output.includes("alive")) controller.abort();
                    },
                }),
            ),
            /cancelled/,
        );
        const stopped = output;
        await new Promise((resolve) => setTimeout(resolve, 60));
        assert.equal(output, stopped);
    },
);
