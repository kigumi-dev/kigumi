export interface ServerClient {
    start(): Promise<void>;
    // Stops a running server; must not throw for a client that never started.
    stop(): Promise<void>;
    dispose(): Promise<void> | void;
}

export interface ControllerDeps<B> {
    // undefined means there is nothing to start (not installed, error).
    resolve(): Promise<B | undefined>;
    create(bin: B): ServerClient;
    log(message: string): void;
    startTimeoutMs?: number;
}

// Serializes start, stop and restart so two requests never leave two
// servers running, and never reuses a client whose start failed.
export class ServerController<B> {
    private client: ServerClient | undefined;
    private chain: Promise<unknown> = Promise.resolve();
    private closed = false;
    private starting: AbortController | undefined;

    constructor(private readonly deps: ControllerDeps<B>) {}

    private enqueue<T>(op: () => Promise<T>): Promise<T> {
        const next = this.chain.then(op, op);
        this.chain = next.catch(() => {});
        return next;
    }

    restart(): Promise<boolean> {
        return this.enqueue(async () => {
            await this.teardown();
            return this.startNew();
        });
    }

    start(): Promise<boolean> {
        return this.enqueue(async () => {
            if (this.client) {
                return true;
            }
            return this.startNew();
        });
    }

    stop(): Promise<void> {
        return this.enqueue(() => this.teardown());
    }

    close(): Promise<void> {
        this.closed = true;
        this.starting?.abort();
        return this.stop();
    }

    get running(): boolean {
        return this.client !== undefined;
    }

    private async teardown(): Promise<void> {
        const c = this.client;
        this.client = undefined;
        if (!c) {
            return;
        }
        try {
            await c.stop();
        } catch (err) {
            this.deps.log(`stopping the language server failed: ${err}`);
        }
        try {
            await c.dispose();
        } catch (err) {
            this.deps.log(`disposing the language client failed: ${err}`);
        }
    }

    private async startNew(): Promise<boolean> {
        if (this.closed) {
            return false;
        }
        try {
            const bin = await this.deps.resolve();
            if (this.closed || bin === undefined) {
                return false;
            }
            const c = this.deps.create(bin);
            this.client = c;
            const abort = new AbortController();
            this.starting = abort;
            let timer: NodeJS.Timeout | undefined;
            const cancelled = new Promise<never>((_, reject) => {
                abort.signal.addEventListener(
                    "abort",
                    () => reject(new Error("language server start cancelled")),
                    { once: true },
                );
                timer = setTimeout(
                    () =>
                        reject(
                            new Error(
                                "language server initialization timed out",
                            ),
                        ),
                    this.deps.startTimeoutMs ?? 30_000,
                );
            });
            try {
                await Promise.race([c.start(), cancelled]);
            } finally {
                clearTimeout(timer);
                this.starting = undefined;
            }
            return !this.closed;
        } catch (err) {
            this.deps.log(`language server failed to start: ${err}`);
            await this.teardown();
            return false;
        }
    }
}
