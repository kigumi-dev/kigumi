import * as vscode from "vscode";
import {
    LanguageClient,
    type LanguageClientOptions,
    type ServerOptions,
    State,
} from "vscode-languageclient/node";
import { type ServerClient, ServerController } from "./toolchain/controller";
import { ToolchainManager } from "./toolchain/manager";
import type { BinaryResolution } from "./toolchain/resolve";
import { readSettings } from "./toolchain/settings";
import { dependencyWorkspaceOptions } from "./workspace";

let output: vscode.LogOutputChannel;
let manager: ToolchainManager;
let controller: ServerController<BinaryResolution>;
let runningCommand: string | undefined;

function serverOptions(bin: BinaryResolution): {
    command: string;
    args: string[];
    stdRoot: string;
} {
    const args = ["lsp"];
    // A managed binary embeds std, so it never gets --std.
    const stdRoot =
        bin.source === "managed"
            ? ""
            : readSettings(vscode.workspace.isTrusted).stdRoot;
    if (stdRoot !== "") {
        args.push("--std", stdRoot);
    }
    return { command: bin.command, args, stdRoot };
}

function createClient(bin: BinaryResolution): ServerClient {
    const server = serverOptions(bin);
    const watcher = vscode.workspace.createFileSystemWatcher("**/*.kg");
    const clientOptions: LanguageClientOptions = {
        documentSelector: [{ scheme: "file", language: "kigumi" }],
        synchronize: { fileEvents: watcher },
        initializationOptions: {
            stdRoot: server.stdRoot,
            ...dependencyWorkspaceOptions(),
        },
        outputChannel: output,
        traceOutputChannel: output,
    };
    const client = new LanguageClient(
        "kigumi",
        "Kigumi Language Server",
        server as ServerOptions,
        clientOptions,
    );
    runningCommand = bin.command;
    output.info(`starting ${server.command} ${server.args.join(" ")}`);
    return {
        start: async () => {
            try {
                await client.start();
            } catch (err) {
                output.error(`could not start ${server.command}: ${err}`);
                output.show(true);
                void vscode.window.showErrorMessage(
                    `Kigumi: could not start "${server.command} lsp". Check the toolchain with "Kigumi: Show Toolchain" or set kigumi.serverPath.`,
                );
                throw err;
            }
        },
        // stop() throws for a client whose start failed.
        stop: async () => {
            if (client.state === State.Running) {
                await client.stop();
            }
        },
        dispose: async () => {
            watcher.dispose();
            await client.dispose();
        },
    };
}

// Event handlers must not leak rejections.
async function guard(fn: () => Promise<unknown>): Promise<void> {
    try {
        await fn();
    } catch (err) {
        output.error(`${err}`);
    }
}

const restartingSettings = [
    "kigumi.serverPath",
    "kigumi.stdRoot",
    "kigumi.workspaceFile",
    "kigumi.workspaceNoLocal",
    "kigumi.toolchain.mode",
    "kigumi.toolchain.channel",
    "kigumi.toolchain.version",
    "kigumi.toolchain.indexUrl",
    "kigumi.toolchain.autoUpdate",
];

export async function activate(
    context: vscode.ExtensionContext,
): Promise<void> {
    output = vscode.window.createOutputChannel("Kigumi Language Server", {
        log: true,
    });
    controller = new ServerController<BinaryResolution>({
        resolve: async () => {
            const bin = await manager.resolveForStart();
            if (!bin) {
                runningCommand = undefined;
            }
            return bin;
        },
        create: createClient,
        log: (m) => {
            output.warn(m);
            output.show(true);
        },
    });
    manager = new ToolchainManager(context, output, controller);
    const modWatcher = vscode.workspace.createFileSystemWatcher("**/mod.kg");
    const onModChange = () =>
        guard(async () => {
            const r = await manager.resolve();
            if (r.kind === "binary" && r.command !== runningCommand) {
                await controller.restart();
            }
        });
    context.subscriptions.push(
        output,
        manager,
        modWatcher,
        modWatcher.onDidChange(onModChange),
        modWatcher.onDidCreate(onModChange),
        modWatcher.onDidDelete(onModChange),
        vscode.commands.registerCommand("kigumi.showServerLog", () =>
            output.show(),
        ),
        vscode.commands.registerCommand("kigumi.restartServer", () =>
            controller.restart(),
        ),
        vscode.commands.registerCommand("kigumi.installToolchain", () =>
            manager.installAndSwitch(),
        ),
        vscode.commands.registerCommand("kigumi.updateToolchain", () =>
            manager.checkForUpdate({ manual: true, force: true }),
        ),
        vscode.commands.registerCommand("kigumi.selectToolchainVersion", () =>
            manager.selectVersion(),
        ),
        vscode.commands.registerCommand(
            "kigumi.uninstallToolchainVersion",
            () => manager.uninstallVersion(),
        ),
        vscode.commands.registerCommand("kigumi.clearToolchainSkipList", () =>
            manager.clearSkipList(),
        ),
        vscode.commands.registerCommand("kigumi.resetToolchainIndexState", () =>
            manager.resetIndexState(),
        ),
        vscode.commands.registerCommand("kigumi.showToolchain", () =>
            manager.show(),
        ),
        vscode.workspace.onDidChangeConfiguration((e) =>
            guard(async () => {
                if (restartingSettings.some((k) => e.affectsConfiguration(k))) {
                    output.info("configuration changed, restarting");
                    await controller.restart();
                }
            }),
        ),
        vscode.workspace.onDidGrantWorkspaceTrust(() =>
            guard(async () => {
                output.info(
                    "workspace trust granted, restarting to honor workspace settings",
                );
                await controller.restart();
            }),
        ),
    );
    await manager.init();
    await controller.start();
    void guard(() => manager.checkForUpdate({ manual: false, force: false }));
}

export async function deactivate(): Promise<void> {
    manager?.dispose();
    await controller?.close();
}
