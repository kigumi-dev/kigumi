import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";
import { fileURLToPath } from "node:url";
import { runTests } from "@vscode/test-electron";

const root = fileURLToPath(new URL("..", import.meta.url));
const compiler = process.env.KIGUMI_TEST_COMPILER;
if (!compiler || !path.isAbsolute(compiler)) {
    throw new Error(
        "Set KIGUMI_TEST_COMPILER to an absolute Kigumi binary path.",
    );
}
await fs.access(compiler);
const scratch = await fs.mkdtemp(path.join(os.tmpdir(), "kigumi-vscode-"));
try {
    const workspace = path.join(scratch, "workspace");
    await fs.mkdir(path.join(workspace, ".vscode"), { recursive: true });
    await fs.writeFile(
        path.join(workspace, ".vscode", "settings.json"),
        JSON.stringify({
            "kigumi.serverPath": compiler,
            "kigumi.toolchain.mode": "path",
            "kigumi.toolchain.autoUpdate": "off",
            "files.autoSave": "off",
        }),
    );
    await runTests({
        version: process.env.KIGUMI_VSCODE_TEST_VERSION || "1.85.2",
        vscodeExecutablePath: process.env.KIGUMI_VSCODE_TEST_EXECUTABLE,
        extensionDevelopmentPath: root,
        extensionTestsPath: path.join(root, "out", "integration", "index.js"),
        reuseMachineInstall: false,
        launchArgs: [
            workspace,
            "--disable-extensions",
            "--disable-workspace-trust",
            "--skip-welcome",
            "--skip-release-notes",
            "--disable-gpu",
            `--user-data-dir=${path.join(scratch, "user")}`,
            `--extensions-dir=${path.join(scratch, "extensions")}`,
        ],
    });
} finally {
    await fs.rm(scratch, { recursive: true, force: true });
}
