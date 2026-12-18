import * as vscode from "vscode";
import { display } from "./buildid";
import { type IndexBuild, loadManifest } from "./index";
import type { Get } from "./net";
import type { Platform } from "./platform";
import type { InstalledBuild, Store } from "./store";
import { probeVersion, verifyBuildVersion } from "./version";

export interface ManagedInstall {
    store: Store;
    platform: Platform;
    get: Get;
    signal: AbortSignal;
    output: Pick<vscode.LogOutputChannel, "info">;
}

export async function installManagedBuild(
    build: IndexBuild,
    opts: ManagedInstall,
): Promise<InstalledBuild> {
    opts.signal.throwIfAborted();
    return vscode.window.withProgress(
        {
            location: vscode.ProgressLocation.Notification,
            title: `${build.source ? "Building" : "Installing"} Kigumi ${display(build)}`,
            cancellable: true,
        },
        async (progress, token) => {
            const abort = new AbortController();
            const cancellation = token.onCancellationRequested(() =>
                abort.abort(),
            );
            const onDispose = () => abort.abort();
            opts.signal.addEventListener("abort", onDispose, { once: true });
            if (token.isCancellationRequested || opts.signal.aborted)
                abort.abort();
            const signal = abort.signal;
            const verify = async (bin: string, compat = build.compat) => {
                signal.throwIfAborted();
                verifyBuildVersion(await probeVersion(bin), {
                    ...build,
                    compat,
                });
                signal.throwIfAborted();
            };
            try {
                if (build.source) {
                    const installed = await opts.store.installSource({
                        build,
                        signal,
                        verify,
                        onProgress: (message) => progress.report({ message }),
                        onOutput: (text) => opts.output.info(text),
                    });
                    signal.throwIfAborted();
                    return installed;
                }
                const manifest = await loadManifest(build, opts.get, signal);
                let reported = 0;
                const installed = await opts.store.install({
                    build,
                    manifest,
                    platform: opts.platform,
                    get: opts.get,
                    signal,
                    onProgress: (got, total) => {
                        const pct = total > 0 ? (got / total) * 100 : 0;
                        progress.report({ increment: pct - reported });
                        reported = pct;
                    },
                    verify: (bin) =>
                        verify(bin, manifest.compat ?? build.compat),
                });
                signal.throwIfAborted();
                return installed;
            } finally {
                cancellation.dispose();
                opts.signal.removeEventListener("abort", onDispose);
            }
        },
    );
}
