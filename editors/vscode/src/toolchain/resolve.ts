import { type BuildId, compare, matchesPrefix } from "./buildid";
import { satisfiesCompat } from "./compat";
import type { InstalledBuild } from "./store";
import { infoBuild, type Probe, type VersionInfo } from "./version";

export type Mode = "auto" | "managed" | "path";

export interface ResolveInput {
    trusted: boolean;
    serverPath: string;
    mode: Mode;
    // "latest" or a full or abbreviated commit hash.
    version: string;
    modCompat?: string;
    // Id of the managed build the update flow last switched to.
    current?: string;
    // Build ids that failed to start recently; never picked automatically.
    excluded?: string[];
}

export interface ResolveEnv {
    probe(command: string): Promise<Probe>;
    findOnPath(): Promise<string | undefined>;
    realpath(p: string): Promise<string>;
    installed(): Promise<InstalledBuild[]>;
}

export type Source = "setting" | "path" | "managed";

export interface BinaryResolution {
    kind: "binary";
    command: string;
    source: Source;
    info?: VersionInfo;
    build?: BuildId;
    // Managed by something else (Nix); never replaced or updated.
    external: boolean;
    reason: string;
}

export type Resolution =
    | BinaryResolution
    | {
          kind: "install";
          pin?: string;
          compat?: string;
          reason: string;
          // Why a kigumi found on PATH was not used.
          note?: string;
      }
    | { kind: "error"; message: string; reason: string };

export function isNixStore(realPath: string): boolean {
    return realPath.replaceAll("\\", "/").startsWith("/nix/store/");
}

export function isPin(version: string): boolean {
    const v = version.trim();
    return v !== "" && v !== "latest";
}

export async function resolve(
    input: ResolveInput,
    env: ResolveEnv,
): Promise<Resolution> {
    const serverPath = input.trusted ? input.serverPath.trim() : "";
    const modCompat = input.trusted ? input.modCompat : undefined;
    const pin = isPin(input.version) ? input.version.trim() : undefined;

    if (serverPath !== "") {
        const probe = await env.probe(serverPath);
        if (unusable(probe)) {
            return {
                kind: "error",
                message: `kigumi.serverPath "${serverPath}" does not exist or is not executable.`,
                reason: `kigumi.serverPath is set to ${serverPath}`,
            };
        }
        return binaryFromCommand(
            serverPath,
            "setting",
            probe,
            await isExternal(env, serverPath),
            "kigumi.serverPath is set",
        );
    }

    if (input.mode === "path") {
        const onPath = await env.findOnPath();
        const probe = onPath ? await env.probe(onPath) : undefined;
        if (!onPath || !probe || unusable(probe)) {
            return {
                kind: "error",
                message:
                    'kigumi.toolchain.mode is "path" but no kigumi executable was found on PATH.',
                reason: "mode is path",
            };
        }
        return binaryFromCommand(
            onPath,
            "path",
            probe,
            await isExternal(env, onPath),
            "mode is path",
        );
    }

    let note: string | undefined;
    if (input.mode === "auto") {
        const onPath = await env.findOnPath();
        if (onPath) {
            const probe = await env.probe(onPath);
            if (!unusable(probe) && pathSatisfies(probe, pin, modCompat)) {
                return binaryFromCommand(
                    onPath,
                    "path",
                    probe,
                    await isExternal(env, onPath),
                    pin
                        ? `PATH build matches pin ${pin}`
                        : "PATH build is acceptable",
                );
            }
            note = ignoredReason(onPath, probe, pin, modCompat);
        }
    }

    return fromStore(input, env, pin, modCompat, note);
}

function ignoredReason(
    onPath: string,
    probe: Probe,
    pin: string | undefined,
    modCompat: string | undefined,
): string | undefined {
    switch (probe.kind) {
        case "denied":
            return `kigumi at ${onPath} was ignored: it is not executable`;
        case "timeout":
            return `kigumi at ${onPath} was ignored: its version probe timed out`;
        case "unknown":
            return modCompat || pin
                ? `kigumi at ${onPath} was ignored: its version cannot be read, so it cannot be checked against ${pin ? `the pin ${pin}` : "mod.kg"}`
                : undefined;
        case "ok":
            return `kigumi at ${onPath} was ignored: it does not satisfy ${pin ? `the pin ${pin}` : "mod.kg"}`;
        default:
            return undefined;
    }
}

function unusable(probe: Probe): boolean {
    return (
        probe.kind === "missing" ||
        probe.kind === "denied" ||
        probe.kind === "timeout"
    );
}

function pathSatisfies(
    probe: Probe,
    pin: string | undefined,
    modCompat: string | undefined,
): boolean {
    if (probe.kind !== "ok" || probe.info.commit === "unknown") {
        // Its compat cannot be checked, so mod.kg's requirement rules it out.
        return pin === undefined && !modCompat;
    }
    if (pin !== undefined) {
        if (!matchesPrefix(probe.info.commit, pin)) {
            return false;
        }
    }
    return satisfiesCompat(probe.info.compat, modCompat);
}

async function isExternal(env: ResolveEnv, command: string): Promise<boolean> {
    try {
        return isNixStore(await env.realpath(command));
    } catch {
        return false;
    }
}

function binaryFromCommand(
    command: string,
    source: Source,
    probe: Probe,
    external: boolean,
    reason: string,
): Resolution {
    const info = probe.kind === "ok" ? probe.info : undefined;
    return {
        kind: "binary",
        command,
        source,
        info,
        build: info ? infoBuild(info) : undefined,
        external,
        reason,
    };
}

async function fromStore(
    input: ResolveInput,
    env: ResolveEnv,
    pin: string | undefined,
    modCompat: string | undefined,
    note: string | undefined,
): Promise<Resolution> {
    const installed = await env.installed();
    if (pin !== undefined) {
        const hits = installed.filter((b) => matchesPrefix(b.commit, pin));
        const distinct = new Set(hits.map((b) => b.commit));
        if (distinct.size > 1) {
            return {
                kind: "error",
                message: `Toolchain pin "${pin}" matches more than one installed build: ${[...new Set(hits.map((b) => b.id))].join(", ")}.`,
                reason: `pin ${pin} is ambiguous`,
            };
        }
        if (hits.length === 1) {
            const hit = hits[0];
            if (
                input.excluded?.includes(hit.id) ||
                !satisfiesCompat(hit.compat, modCompat)
            ) {
                return {
                    kind: "error",
                    message: `Pinned build ${pin} cannot be used: it failed to start or does not meet mod.kg requirements. Change the pin or clear its failure status before retrying.`,
                    reason: `pinned build ${pin} is unavailable`,
                };
            }
            return managed(hit, `pinned to ${pin}`);
        }
        return {
            kind: "install",
            pin,
            compat: modCompat,
            reason: `pinned build ${pin} is not installed`,
            note,
        };
    }
    const usable = installed.filter(
        (b) =>
            satisfiesCompat(b.compat, modCompat) &&
            !input.excluded?.includes(b.id),
    );
    if (usable.length === 0) {
        return {
            kind: "install",
            compat: modCompat,
            reason: modCompat
                ? `no installed build is compatible with kigumi "${modCompat}"`
                : "no toolchain is installed",
            note,
        };
    }
    const current = usable.find((b) => b.id === input.current);
    const chosen = current ?? [...usable].sort((a, b) => compare(b, a))[0];
    return managed(
        chosen,
        current ? "current build" : "newest installed build",
    );
}

function managed(b: InstalledBuild, reason: string): Resolution {
    return {
        kind: "binary",
        command: b.bin,
        source: "managed",
        build: { commit: b.commit, commitTime: b.commitTime },
        external: false,
        reason,
    };
}
