import * as fs from "node:fs/promises";
import * as path from "node:path";
import * as vscode from "vscode";
import { type BuildId, display } from "./buildid";
import { satisfiesCompat } from "./compat";
import {
    type Index,
    type IndexBuild,
    type IndexCache,
    loadIndex,
    loadManifest,
    pickLatest,
    pickPin,
} from "./index";
import { parseModCompat } from "./modkg";
import { type Get, makeGet, type NetOptions } from "./net";
import { findOnPath } from "./pathenv";
import { currentPlatform, type Platform } from "./platform";
import {
    type BinaryResolution,
    isPin,
    type Resolution,
    type ResolveEnv,
    resolve,
} from "./resolve";
import { readSettings, type Settings } from "./settings";
import { type InstalledBuild, Store } from "./store";
import { switchBuild } from "./switch";
import {
    activeSkips,
    addSkip,
    changesUrl,
    checkIntervalMs,
    decideUpdate,
    dueForCheck,
    headInFuture,
    removeSkip,
} from "./update";
import { probeVersion, verifyBuildVersion } from "./version";
import { checkHead } from "./yank";

const keys = {
    current: "kigumi.toolchain.current",
    previous: "kigumi.toolchain.previous",
    lastHead: "kigumi.toolchain.lastHead",
    lastCheck: "kigumi.toolchain.lastCheck",
    skipped: "kigumi.toolchain.skipped",
    indexCache: "kigumi.toolchain.indexCache",
    promptDismissed: "kigumi.toolchain.installPromptDismissed",
};

export interface ServerControl {
    // Restarts the language client; true when the new server started and
    // completed initialize.
    restart(): Promise<boolean>;
    stop(): Promise<void>;
}

export class ToolchainManager implements vscode.Disposable {
    readonly store: Store | undefined;
    readonly platform: Platform | undefined;
    private readonly status: vscode.StatusBarItem;
    private timer: NodeJS.Timeout | undefined;
    private last: Resolution | undefined;
    private busy = false;
    private offering = false;
    private promptOpen = false;
    private promptDismissed = false;
    private autoWarned = false;
    private disposed = false;
    private readonly lifetime = new AbortController();

    constructor(
        private readonly context: vscode.ExtensionContext,
        private readonly output: vscode.LogOutputChannel,
        private readonly server: ServerControl,
        private readonly netOverride: NetOptions = {},
    ) {
        this.platform = currentPlatform();
        this.store = this.platform
            ? new Store(
                  path.join(context.globalStorageUri.fsPath, "toolchains"),
                  this.platform,
              )
            : undefined;
        this.status = vscode.window.createStatusBarItem(
            vscode.StatusBarAlignment.Right,
            0,
        );
        this.status.command = "kigumi.showToolchain";
        this.status.name = "Kigumi Toolchain";
    }

    dispose(): void {
        this.disposed = true;
        this.lifetime.abort();
        this.status.dispose();
        if (this.timer) {
            clearInterval(this.timer);
        }
    }

    async init(): Promise<void> {
        await this.store?.cleanStaging();
        if (this.disposed) {
            return;
        }
        this.warnAutoUpdate();
        this.timer = setInterval(() => {
            void this.checkForUpdate({ manual: false, force: true });
        }, checkIntervalMs);
    }

    private get(): Get {
        const http = vscode.workspace.getConfiguration("http");
        const url =
            http.get<string>("proxy") ||
            process.env.HTTPS_PROXY ||
            process.env.https_proxy ||
            process.env.ALL_PROXY ||
            process.env.all_proxy;
        const get = makeGet({
            proxy: url
                ? {
                      url,
                      strictSSL: http.get<boolean>("proxyStrictSSL") ?? true,
                      noProxy: process.env.NO_PROXY || process.env.no_proxy,
                  }
                : undefined,
            ...this.netOverride,
        });
        return (url, init) =>
            get(url, {
                ...init,
                signal: init?.signal ?? this.lifetime.signal,
            });
    }

    // Builds are not signed yet, so unattended installs trust the index host.
    private warnAutoUpdate(): void {
        if (this.autoWarned || this.settings().autoUpdate !== "auto") {
            return;
        }
        this.autoWarned = true;
        void vscode.window
            .showWarningMessage(
                'Kigumi: kigumi.toolchain.autoUpdate is "auto", but builds are not signed yet, so anyone who controls the index host can run code on this machine. Use "prompt" until signature verification ships.',
                "Open Settings",
            )
            .then((pick) => {
                if (pick) {
                    void vscode.commands.executeCommand(
                        "workbench.action.openSettings",
                        "kigumi.toolchain.autoUpdate",
                    );
                }
            });
    }

    private get state(): vscode.Memento {
        return this.context.globalState;
    }

    private settings(): Settings {
        return readSettings(vscode.workspace.isTrusted);
    }

    private async modCompat(): Promise<string | undefined> {
        if (!vscode.workspace.isTrusted) {
            return undefined;
        }
        const folder = vscode.workspace.workspaceFolders?.[0];
        if (!folder || folder.uri.scheme !== "file") {
            return undefined;
        }
        try {
            const text = await fs.readFile(
                path.join(folder.uri.fsPath, "mod.kg"),
                "utf8",
            );
            return parseModCompat(text);
        } catch {
            return undefined;
        }
    }

    private env(): ResolveEnv {
        return {
            probe: probeVersion,
            findOnPath: () => findOnPath("kigumi"),
            realpath: (p) => fs.realpath(p),
            installed: async () => (await this.store?.list()) ?? [],
        };
    }

    async resolve(): Promise<Resolution> {
        const s = this.settings();
        const r = await resolve(
            {
                trusted: vscode.workspace.isTrusted,
                serverPath: s.serverPath,
                mode: s.mode,
                version: s.version,
                modCompat: await this.modCompat(),
                current: this.state.get<string>(keys.current),
                excluded: activeSkips(this.state.get(keys.skipped), Date.now()),
            },
            this.env(),
        );
        this.last = r;
        this.updateStatus(r);
        this.output.info(`toolchain: ${describe(r)}`);
        return r;
    }

    // Resolves; when nothing is installed the offer to install runs in the
    // background and the server starts once it finishes.
    async resolveForStart(): Promise<BinaryResolution | undefined> {
        const r = await this.resolve();
        if (r.kind === "install") {
            void this.offerInstall(r).catch((err) =>
                this.output.error(`install offer failed: ${err}`),
            );
            return undefined;
        }
        if (r.kind === "error") {
            void vscode.window.showErrorMessage(`Kigumi: ${r.message}`);
            return undefined;
        }
        return r;
    }

    private async offerInstall(
        r: Extract<Resolution, { kind: "install" }>,
    ): Promise<void> {
        const s = this.settings();
        const silent = s.autoUpdate === "auto" && s.mode === "managed";
        if (!silent) {
            if (
                this.promptOpen ||
                this.promptDismissed ||
                this.context.workspaceState.get<boolean>(keys.promptDismissed)
            ) {
                return;
            }
            this.promptOpen = true;
            try {
                if (!(await this.promptInstall(r))) {
                    return;
                }
            } finally {
                this.promptOpen = false;
            }
        }
        await this.installFor(r);
    }

    // True when the user agreed to install.
    private async promptInstall(
        r: Extract<Resolution, { kind: "install" }>,
    ): Promise<boolean> {
        const install = r.pin ? `Install ${r.pin}` : "Install latest";
        const settings = "Open Settings";
        const never = "Don't Show Again for This Workspace";
        const pick = await vscode.window.showWarningMessage(
            (r.pin
                ? `Kigumi: build ${r.pin} is not installed.`
                : "Kigumi: no compiler was found.") +
                (r.note ? ` ${r.note}.` : ""),
            install,
            settings,
            never,
        );
        if (pick === install) {
            return true;
        }
        this.promptDismissed = true;
        if (pick === settings) {
            await vscode.commands.executeCommand(
                "workbench.action.openSettings",
                "kigumi.toolchain",
            );
        } else if (pick === never) {
            await this.context.workspaceState.update(
                keys.promptDismissed,
                true,
            );
        }
        return false;
    }

    private async installFor(
        r: Extract<Resolution, { kind: "install" }>,
    ): Promise<boolean> {
        const settings = this.settings();
        if (
            settings.serverPath ||
            settings.mode === "path" ||
            (isPin(settings.version) ? settings.version : undefined) !== r.pin
        ) {
            return false;
        }
        if (!this.beginOperation()) {
            return false;
        }
        try {
            const pending = await this.resolve();
            if (pending.kind !== "install" || pending.pin !== r.pin) {
                return false;
            }
            const index = await this.freshIndex();
            const build = this.pickBuild(index, pending.pin, pending.compat);
            if (!build) {
                return false;
            }
            const done = await this.installBuild(build);
            if (
                this.disposed ||
                this.settings().mode === "path" ||
                this.settings().serverPath ||
                this.settings().version !== settings.version ||
                (await this.modCompat()) !== pending.compat
            ) {
                return false;
            }
            return await this.switchTo(done);
        } catch (err) {
            this.fail("install", err);
            return false;
        } finally {
            this.busy = false;
        }
    }

    private pickBuild(
        index: Index,
        pin: string | undefined,
        compat: string | undefined,
    ): IndexBuild | undefined {
        const s = this.settings();
        if (pin) {
            const hit = pickPin(index, pin);
            if (hit.kind === "found") {
                if (!satisfiesCompat(hit.build.compat, compat)) {
                    void vscode.window.showErrorMessage(
                        `Kigumi: pinned build ${pin} does not meet kigumi "${compat}".`,
                    );
                    return undefined;
                }
                return hit.build;
            }
            const why =
                hit.kind === "ambiguous"
                    ? "matches more than one build"
                    : hit.kind === "invalid"
                      ? "is not a commit hash"
                      : "is not in the build index (it may have been removed)";
            void vscode.window.showErrorMessage(
                `Kigumi: toolchain pin "${pin}" ${why}.`,
            );
            return undefined;
        }
        if (!this.platform) {
            return undefined;
        }
        const pick = pickLatest(index, {
            channel: s.channel,
            compat,
            platform: this.platform,
        });
        if (!pick.build) {
            void vscode.window.showErrorMessage(
                compat
                    ? `Kigumi: no published build for ${this.platform.os}/${this.platform.arch} is compatible with kigumi "${compat}".`
                    : `Kigumi: no published build for ${this.platform.os}/${this.platform.arch}.`,
            );
            return undefined;
        }
        if (pick.headIncompatible) {
            void vscode.window.showWarningMessage(
                `Kigumi: the newest build does not match kigumi "${compat}"; using ${display(pick.build)}.`,
            );
        }
        return pick.build;
    }

    async fetchIndex(): Promise<{
        index: Index;
        stale: boolean;
        rollback: boolean;
    }> {
        const url = this.settings().indexUrl;
        const cache = this.state.get<IndexCache & { url?: string }>(
            keys.indexCache,
        );
        const usable = cache?.url === url ? cache : undefined;
        const loaded = await loadIndex(url, usable, this.get());
        await this.state.update(keys.indexCache, { ...loaded.cache, url });
        const head = loaded.index.builds[0];
        const seen = this.state.get<{
            commit: string;
            commitTime: string;
            url?: string;
        }>(keys.lastHead);
        const lastSeen = seen?.url === url ? seen : undefined;
        const verdict = checkHead(
            head,
            lastSeen,
            new Set(loaded.index.builds.map((b) => b.commit)),
        );
        const rollback =
            verdict === "rollback" || headInFuture(head, Date.now());
        if (head && !rollback) {
            await this.state.update(keys.lastHead, {
                commit: head.commit,
                commitTime: head.commitTime,
                url,
            });
        }
        if (rollback) {
            this.output.warn(
                `index head ${display(head)} is older than the last seen build or dated in the future`,
            );
        } else if (verdict === "yanked") {
            this.output.warn(
                `the last seen head ${lastSeen?.commit.slice(0, 12)} is no longer in the index; using ${display(head)}`,
            );
        }
        return { index: loaded.index, stale: loaded.stale, rollback };
    }

    // For every path that installs from the index.
    private async freshIndex(): Promise<Index> {
        const { index, rollback } = await this.fetchIndex();
        if (rollback) {
            throw new Error(
                'the build index is older than one seen before or dated in the future; use "Kigumi: Reset Toolchain Index State" if that is expected',
            );
        }
        return index;
    }

    async resetIndexState(): Promise<void> {
        for (const k of [keys.lastHead, keys.indexCache, keys.lastCheck]) {
            await this.state.update(k, undefined);
        }
        void vscode.window.showInformationMessage(
            "Kigumi: toolchain index state was reset.",
        );
    }

    async clearSkipList(): Promise<void> {
        await this.state.update(keys.skipped, undefined);
        void vscode.window.showInformationMessage(
            "Kigumi: skipped toolchain builds were cleared.",
        );
    }

    async installBuild(build: IndexBuild): Promise<InstalledBuild> {
        this.lifetime.signal.throwIfAborted();
        const { store, platform } = this;
        if (!store || !platform) {
            throw new Error("this platform has no published toolchain");
        }
        return vscode.window.withProgress(
            {
                location: vscode.ProgressLocation.Notification,
                title: `Installing Kigumi ${display(build)}`,
                cancellable: true,
            },
            async (progress, token) => {
                const abort = new AbortController();
                const cancellation = token.onCancellationRequested(() =>
                    abort.abort(),
                );
                const onDispose = () => abort.abort();
                this.lifetime.signal.addEventListener("abort", onDispose, {
                    once: true,
                });
                const signal = abort.signal;
                if (token.isCancellationRequested || this.disposed) {
                    abort.abort();
                }
                const get = this.get();
                try {
                    const manifest = await loadManifest(build, get, signal);
                    let reported = 0;
                    const done = await store.install({
                        build,
                        manifest,
                        platform,
                        get,
                        signal,
                        onProgress: (got, total) => {
                            const pct = total > 0 ? (got / total) * 100 : 0;
                            progress.report({ increment: pct - reported });
                            reported = pct;
                        },
                        verify: async (bin) => {
                            signal.throwIfAborted();
                            verifyBuildVersion(await probeVersion(bin), {
                                ...build,
                                compat: manifest.compat ?? build.compat,
                            });
                            signal.throwIfAborted();
                        },
                    });
                    signal.throwIfAborted();
                    await this.prune(done.id);
                    return done;
                } finally {
                    cancellation.dispose();
                    this.lifetime.signal.removeEventListener(
                        "abort",
                        onDispose,
                    );
                }
            },
        );
    }

    private async prune(installed: string): Promise<void> {
        if (!this.store) {
            return;
        }
        const keep = new Set<string>([installed]);
        for (const k of [keys.current, keys.previous]) {
            const id = this.state.get<string>(k);
            if (id) {
                keep.add(id);
            }
        }
        const version = this.settings().version;
        if (isPin(version)) {
            const hit = await this.store.find(version);
            if (hit) {
                keep.add(hit.id);
            }
        }
        const removed = await this.store.prune(keep);
        if (removed.length > 0) {
            this.output.info(`removed old toolchains: ${removed.join(", ")}`);
        }
    }

    // Makes build the current one and restarts; falls back to the previous
    // build when the new server does not stay up.
    async switchTo(build: InstalledBuild): Promise<boolean> {
        if (this.disposed) {
            return false;
        }
        const prev =
            this.last?.kind === "binary" && this.last.source === "managed"
                ? this.last.build
                : undefined;
        const prevId = prev ? display(prev) : undefined;
        const result = await switchBuild(
            {
                setCurrent: async (id) => {
                    await this.state.update(keys.current, id);
                },
                setPrevious: async (id) => {
                    await this.state.update(keys.previous, id);
                },
                skip: (id) => this.skip(id),
                restart: () => this.server.restart(),
            },
            prevId,
            build.id,
        );
        if (result.ok) {
            await this.store?.touch(build);
            await this.noteIfOverridden(build);
            return true;
        }
        const fallback = this.last;
        const back =
            fallback?.kind === "binary" ? ` using ${describe(fallback)}` : "";
        if (!result.recovered) {
            this.status.text = "$(error) Kigumi: server failed to start";
        }
        void vscode.window.showErrorMessage(
            result.recovered
                ? `Kigumi: ${build.id} failed to start; fell back${back}.`
                : `Kigumi: ${build.id} failed to start and nothing could be started instead.`,
        );
        return false;
    }

    // Install or select succeeded but a PATH binary, setting or pin still wins.
    private async noteIfOverridden(build: InstalledBuild): Promise<void> {
        const r = this.last;
        if (r?.kind === "binary" && r.command !== build.bin) {
            void vscode.window.showWarningMessage(
                `Kigumi: ${build.id} is installed, but ${r.command} is used instead (${r.reason}).`,
            );
        }
    }

    private async skip(id: string): Promise<void> {
        await this.state.update(
            keys.skipped,
            addSkip(this.state.get(keys.skipped), id, Date.now()),
        );
    }

    private async unskip(id: string): Promise<void> {
        await this.state.update(
            keys.skipped,
            removeSkip(this.state.get(keys.skipped), id, Date.now()),
        );
    }

    async checkForUpdate(opts: {
        manual: boolean;
        force: boolean;
    }): Promise<void> {
        const s = this.settings();
        const { manual } = opts;
        if (this.disposed || !this.platform) {
            return;
        }
        if (!manual && s.autoUpdate === "off") {
            return;
        }
        if (this.busy) {
            if (manual) {
                void vscode.window.showInformationMessage(
                    "Kigumi: an update check or install is already running.",
                );
            }
            return;
        }
        const r = this.last;
        if (!r || r.kind !== "binary" || r.source !== "managed" || !r.build) {
            if (manual) {
                void vscode.window.showInformationMessage(
                    "Kigumi: the running compiler is not managed by the extension, so there is nothing to update.",
                );
            }
            return;
        }
        if (isPin(s.version)) {
            if (manual) {
                void vscode.window.showInformationMessage(
                    `Kigumi: the toolchain is pinned to ${s.version}. Use "Kigumi: Select Toolchain Version" and choose latest to follow updates.`,
                );
            }
            return;
        }
        if (
            !opts.force &&
            !dueForCheck(this.state.get<number>(keys.lastCheck), Date.now())
        ) {
            return;
        }
        let candidate: IndexBuild | undefined;
        this.busy = true;
        try {
            const { index, rollback, stale } = await this.fetchIndex();
            if (!stale) {
                await this.state.update(keys.lastCheck, Date.now());
            }
            if (rollback) {
                if (manual) {
                    void vscode.window.showWarningMessage(
                        "Kigumi: the build index is older than one seen before; ignoring it.",
                    );
                }
                return;
            }
            candidate = decideUpdate({
                index,
                channel: s.channel,
                platform: this.platform,
                compat: await this.modCompat(),
                current: r.build,
                skipped: manual
                    ? []
                    : activeSkips(this.state.get(keys.skipped), Date.now()),
            });
            if (!candidate && manual) {
                void vscode.window.showInformationMessage(
                    "Kigumi: the toolchain is up to date.",
                );
            }
        } catch (err) {
            if (manual) {
                this.fail("update check", err);
            } else {
                this.output.debug(`update check failed: ${err}`);
            }
            return;
        } finally {
            this.busy = false;
        }
        if (!candidate) {
            return;
        }
        if (manual || s.autoUpdate === "auto") {
            await this.apply(candidate);
        } else {
            await this.offer(candidate, r.build);
        }
    }

    private async offer(candidate: IndexBuild, from: BuildId): Promise<void> {
        if (this.offering) {
            return;
        }
        this.offering = true;
        try {
            await this.offerLoop(candidate, from);
        } finally {
            this.offering = false;
        }
    }

    private async offerLoop(
        candidate: IndexBuild,
        from: BuildId,
    ): Promise<void> {
        const id = display(candidate);
        for (;;) {
            const pick = await vscode.window.showInformationMessage(
                `Kigumi: build ${id} is available.`,
                "Update",
                "Later",
                "Skip This Build",
                "Changes",
            );
            if (pick === "Changes") {
                await vscode.env.openExternal(
                    vscode.Uri.parse(changesUrl(from, candidate)),
                );
                continue;
            }
            if (pick === "Update") {
                await this.apply(candidate);
            } else if (pick === "Skip This Build") {
                await this.skip(id);
            }
            return;
        }
    }

    private async apply(candidate: IndexBuild): Promise<void> {
        if (!this.beginOperation()) {
            return;
        }
        try {
            if (!(await this.updateStillApplies(candidate))) {
                return;
            }
            const installed = await this.installBuild(candidate);
            if (!(await this.updateStillApplies(candidate))) {
                return;
            }
            await this.unskip(installed.id);
            if (await this.switchTo(installed)) {
                void vscode.window.showInformationMessage(
                    `Kigumi: updated to ${installed.id}.`,
                );
            }
        } catch (err) {
            this.fail("update", err);
        } finally {
            this.busy = false;
        }
    }

    // Installs the newest (or given) build and makes it the current one.
    async installAndSwitch(build?: IndexBuild): Promise<void> {
        if (!this.beginOperation()) {
            return;
        }
        try {
            let target = build;
            if (!target) {
                const index = await this.freshIndex();
                target = this.pickBuild(
                    index,
                    undefined,
                    await this.modCompat(),
                );
            }
            if (!target) {
                return;
            }
            const installed = await this.installBuild(target);
            await this.unskip(installed.id);
            await this.switchTo(installed);
        } catch (err) {
            this.fail("install", err);
        } finally {
            this.busy = false;
        }
    }

    private beginOperation(): boolean {
        if (this.disposed) {
            return false;
        }
        if (this.busy) {
            void vscode.window.showInformationMessage(
                "Kigumi: an update check or install is already running.",
            );
            return false;
        }
        this.busy = true;
        return true;
    }

    private async updateStillApplies(candidate: IndexBuild): Promise<boolean> {
        if (this.disposed || !this.platform) {
            return false;
        }
        const s = this.settings();
        if (isPin(s.version)) {
            return false;
        }
        const current = await this.resolve();
        return (
            current.kind === "binary" &&
            current.source === "managed" &&
            current.build !== undefined &&
            decideUpdate({
                index: { builds: [candidate] },
                channel: s.channel,
                platform: this.platform,
                compat: await this.modCompat(),
                current: current.build,
                skipped: [],
            }) !== undefined
        );
    }

    async selectVersion(): Promise<void> {
        if (!this.store || !this.platform) {
            void vscode.window.showErrorMessage(
                "Kigumi: there is no published toolchain for this platform.",
            );
            return;
        }
        const platform = this.platform;
        const installed = await this.store.list();
        let remote: IndexBuild[] = [];
        try {
            remote = (await this.freshIndex()).builds.filter(
                (b) =>
                    b.platforms === undefined ||
                    b.platforms.includes(`${platform.os}_${platform.arch}`),
            );
        } catch (err) {
            this.output.warn(`could not load the index: ${err}`);
        }
        type Item = vscode.QuickPickItem & {
            pin: string;
            build?: IndexBuild;
        };
        const items: Item[] = [
            {
                label: "latest",
                description: "follow the update channel",
                pin: "latest",
            },
        ];
        const seen = new Set<string>();
        for (const b of installed
            .slice()
            .sort((a, c) => c.commitTime.localeCompare(a.commitTime))) {
            seen.add(b.commit);
            items.push({
                label: b.id,
                description: "installed",
                pin: b.commit,
            });
        }
        for (const b of remote) {
            if (!seen.has(b.commit)) {
                items.push({
                    label: display(b),
                    description: b.tag ? `download (${b.tag})` : "download",
                    pin: b.commit,
                    build: b,
                });
            }
        }
        const pick = await vscode.window.showQuickPick(items, {
            title: "Select Kigumi Toolchain Version",
            placeHolder: "Choose a build or latest",
        });
        if (!pick || !this.beginOperation()) {
            return;
        }
        try {
            if (pick.build) {
                const done = await this.installBuild(pick.build);
                await this.unskip(done.id);
            }
            const cfg = vscode.workspace.getConfiguration("kigumi");
            await cfg.update(
                "toolchain.version",
                pick.pin,
                vscode.ConfigurationTarget.Global,
            );
            const seen = cfg.inspect<string>("toolchain.version");
            if (
                seen?.workspaceValue !== undefined ||
                seen?.workspaceFolderValue !== undefined
            ) {
                void vscode.window.showWarningMessage(
                    "Kigumi: a workspace setting for kigumi.toolchain.version overrides this choice.",
                );
            }
            if (this.settings().mode === "path") {
                void vscode.window.showWarningMessage(
                    'Kigumi: kigumi.toolchain.mode is "path", so the selected build is not used.',
                );
            }
        } catch (err) {
            this.fail("select", err);
        } finally {
            this.busy = false;
        }
    }

    async uninstallVersion(): Promise<void> {
        const store = this.store;
        if (!store) {
            return;
        }
        const installed = await store.list();
        if (installed.length === 0) {
            void vscode.window.showInformationMessage(
                "Kigumi: no managed toolchain is installed.",
            );
            return;
        }
        const running =
            this.last?.kind === "binary" && this.last.source === "managed"
                ? this.last.command
                : undefined;
        const pick = await vscode.window.showQuickPick(
            installed.map((b) => ({
                label: b.id,
                description: b.bin === running ? "in use" : undefined,
                build: b,
            })),
            { title: "Uninstall Kigumi Toolchain Version" },
        );
        if (!pick || !this.beginOperation()) {
            return;
        }
        const inUse =
            this.last?.kind === "binary" &&
            this.last.command === pick.build.bin;
        try {
            if (inUse) {
                await this.server.stop();
            }
            await store.uninstall(pick.build.id);
            if (this.state.get<string>(keys.current) === pick.build.id) {
                await this.state.update(keys.current, undefined);
            }
            void vscode.window.showInformationMessage(
                `Kigumi: removed ${pick.build.id}.`,
            );
        } catch (err) {
            this.fail("uninstall", err);
        } finally {
            try {
                if (inUse && !this.disposed) {
                    await this.server.restart();
                }
            } finally {
                this.busy = false;
            }
        }
    }

    async show(): Promise<void> {
        const r = this.last ?? (await this.resolve());
        const s = this.settings();
        this.output.info(`toolchain: ${describe(r)}`);
        this.output.info(
            `mode=${s.mode} channel=${s.channel} autoUpdate=${s.autoUpdate} version=${s.version}`,
        );
        for (const b of (await this.store?.list()) ?? []) {
            this.output.info(`installed: ${b.id} compat=${b.compat ?? "?"}`);
        }
        this.output.show(true);
    }

    private updateStatus(r: Resolution): void {
        if (r.kind === "binary") {
            const shown =
                r.info?.display ?? (r.build ? display(r.build) : "unknown");
            const src =
                r.source === "managed"
                    ? "managed"
                    : r.source === "path"
                      ? r.external
                          ? "PATH, external"
                          : "PATH"
                      : "setting";
            this.status.text = `Kigumi ${shown} (${src})`;
            this.status.tooltip = `${r.command}\n${r.reason}`;
        } else {
            this.status.text = "Kigumi: no compiler";
            this.status.tooltip = r.reason;
        }
        this.status.show();
    }

    private fail(what: string, err: unknown): void {
        this.output.error(`${what} failed: ${err}`);
        if (String(err).includes("request cancelled")) {
            return;
        }
        void vscode.window.showErrorMessage(`Kigumi: ${what} failed: ${err}`);
    }
}

export function describe(r: Resolution): string {
    if (r.kind === "binary") {
        const shown =
            r.info?.display ?? (r.build ? display(r.build) : "unknown version");
        return `${r.command} (${shown}, ${r.source}${r.external ? ", external" : ""}): ${r.reason}`;
    }
    if (r.kind === "install") {
        return `install needed: ${r.reason}`;
    }
    return `error: ${r.message}`;
}
