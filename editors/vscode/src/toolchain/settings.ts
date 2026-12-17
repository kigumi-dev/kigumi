import * as vscode from "vscode";
import type { Channel } from "./index";
import { defaultIndexUrl } from "./index";
import type { Mode } from "./resolve";

export type AutoUpdate = "prompt" | "auto" | "off";

export interface Settings {
    serverPath: string;
    stdRoot: string;
    mode: Mode;
    channel: Channel;
    autoUpdate: AutoUpdate;
    version: string;
    indexUrl: string;
}

// In an untrusted workspace only user-level values count, and serverPath,
// stdRoot and indexUrl are dropped altogether.
export function readSettings(trusted: boolean): Settings {
    const config = vscode.workspace.getConfiguration("kigumi");
    const pick = <T>(key: string, fallback: T): T => {
        const i = config.inspect<T>(key);
        if (!trusted) {
            return i?.globalValue ?? i?.defaultValue ?? fallback;
        }
        return config.get<T>(key) ?? fallback;
    };
    return {
        serverPath: trusted ? config.get<string>("serverPath") || "" : "",
        stdRoot: trusted ? config.get<string>("stdRoot") || "" : "",
        mode: pick<Mode>("toolchain.mode", "auto"),
        channel: pick<Channel>("toolchain.channel", "builds"),
        autoUpdate: pick<AutoUpdate>("toolchain.autoUpdate", "prompt"),
        version: pick<string>("toolchain.version", "latest").trim() || "latest",
        indexUrl:
            (trusted ? config.get<string>("toolchain.indexUrl") : "") ||
            defaultIndexUrl,
    };
}
