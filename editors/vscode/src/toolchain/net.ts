import * as http from "node:http";
import * as https from "node:https";
import type { Readable } from "node:stream";
import * as tls from "node:tls";
import { CancelledError } from "./errors";

export const headersTimeoutMs = 30_000;
export const idleTimeoutMs = 30_000;
export const defaultDeadlineMs = 60_000;
export const archiveDeadlineMs = 10 * 60_000;
const maxRedirects = 5;

export interface HttpResponse {
    status: number;
    headers: http.IncomingHttpHeaders;
    body: Readable;
}

export interface Proxy {
    url: string;
    strictSSL: boolean;
    // Comma-separated NO_PROXY style list.
    noProxy?: string;
}

export interface NetOptions {
    // Plain http is refused unless this is set; only tests set it.
    allowInsecure?: boolean;
    proxy?: Proxy;
    headersTimeoutMs?: number;
    idleTimeoutMs?: number;
}

export interface GetInit {
    headers?: Record<string, string>;
    signal?: AbortSignal;
    // Covers the whole request including the body.
    deadlineMs?: number;
}

export type Get = (url: string, init?: GetInit) => Promise<HttpResponse>;

export function checkUrl(url: string, allowInsecure = false): URL {
    let u: URL;
    try {
        u = new URL(url);
    } catch {
        throw new Error(`invalid URL: ${JSON.stringify(url)}`);
    }
    if (u.protocol !== "https:" && !(allowInsecure && u.protocol === "http:")) {
        throw new Error(`only https URLs are allowed: ${url}`);
    }
    return u;
}

// Accepts "host:port" without a scheme (assumed http) and bracketed IPv6.
export function parseProxyUrl(raw: string): {
    secure: boolean;
    host: string;
    port: number;
    auth?: string;
} {
    const withScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(raw)
        ? raw
        : `http://${raw}`;
    const u = new URL(withScheme);
    const secure = u.protocol === "https:";
    const host = u.hostname.replace(/^\[|\]$/g, "");
    const port = u.port ? Number(u.port) : secure ? 443 : 80;
    const auth = u.username
        ? `${decodeURIComponent(u.username)}:${decodeURIComponent(u.password)}`
        : undefined;
    return { secure, host, port, auth };
}

export function bypassProxy(
    host: string,
    noProxy: string | undefined,
): boolean {
    if (!noProxy) {
        return false;
    }
    const h = host.toLowerCase().replace(/^\[|\]$/g, "");
    for (const raw of noProxy.split(",")) {
        let e = raw.trim().toLowerCase();
        if (e === "") {
            continue;
        }
        if (e === "*") {
            return true;
        }
        e = e.replace(/:\d+$/, "").replace(/^\*?\./, "");
        if (h === e || h.endsWith(`.${e}`)) {
            return true;
        }
    }
    return false;
}

class ConnectAgent extends https.Agent {
    constructor(
        private readonly proxy: Proxy,
        private readonly timeoutMs: number,
    ) {
        super({ keepAlive: false });
    }

    // biome-ignore lint/suspicious/noExplicitAny: Agent.createConnection is untyped for the callback form.
    createConnection(options: any, cb: any): any {
        const p = parseProxyUrl(this.proxy.url);
        const headers: Record<string, string> = {};
        if (p.auth) {
            headers["Proxy-Authorization"] =
                `Basic ${Buffer.from(p.auth).toString("base64")}`;
        }
        const target = `${options.host}:${options.port || 443}`;
        const lib = p.secure ? https : http;
        const req = lib.request({
            host: p.host,
            port: p.port,
            method: "CONNECT",
            path: target,
            headers: { Host: target, ...headers },
            rejectUnauthorized: this.proxy.strictSSL,
        });
        req.setTimeout(this.timeoutMs, () => {
            req.destroy();
            cb(new Error("proxy did not answer CONNECT"));
        });
        req.on("connect", (res, socket) => {
            if (res.statusCode !== 200) {
                socket.destroy();
                cb(new Error(`proxy refused CONNECT: ${res.statusCode}`));
                return;
            }
            cb(
                null,
                tls.connect({
                    socket,
                    servername: options.servername || options.host,
                    rejectUnauthorized: this.proxy.strictSSL,
                }),
            );
        });
        req.on("error", (err) => cb(err));
        req.end();
    }
}

function once(
    u: URL,
    init: GetInit,
    net: NetOptions,
    deadlineAt: number,
): Promise<HttpResponse> {
    return new Promise((resolve, reject) => {
        const secure = u.protocol === "https:";
        const headersMs = net.headersTimeoutMs ?? headersTimeoutMs;
        const useProxy =
            secure && net.proxy && !bypassProxy(u.hostname, net.proxy.noProxy);
        const agent =
            useProxy && net.proxy
                ? new ConnectAgent(net.proxy, headersMs)
                : undefined;
        let settled = false;
        let res: http.IncomingMessage | undefined;
        const lib = secure ? https : http;
        const req = lib.request(u, {
            method: "GET",
            headers: { "User-Agent": "kigumi-vscode", ...init.headers },
            agent,
        });
        const stop = (err: Error) => {
            clearTimeout(headerTimer);
            clearTimeout(deadlineTimer);
            init.signal?.removeEventListener("abort", onAbort);
            if (res) {
                res.destroy(err);
            } else {
                req.destroy();
            }
            if (!settled) {
                settled = true;
                reject(err);
            }
        };
        const onAbort = () => stop(new CancelledError("request cancelled"));
        // These timers settle the promise themselves: destroying a request
        // that is still waiting on its agent socket emits nothing.
        const headerTimer = setTimeout(
            () => stop(new Error(`no response from ${u.host}`)),
            headersMs,
        );
        const deadlineTimer = setTimeout(
            () => stop(new Error(`request to ${u.host} timed out`)),
            Math.max(1, deadlineAt - Date.now()),
        );
        if (init.signal?.aborted) {
            onAbort();
            return;
        }
        init.signal?.addEventListener("abort", onAbort, { once: true });
        req.on("error", (err) => stop(err));
        req.on("response", (r) => {
            res = r;
            clearTimeout(headerTimer);
            r.setTimeout(net.idleTimeoutMs ?? idleTimeoutMs, () =>
                r.destroy(new Error("download stalled")),
            );
            r.on("close", () => {
                clearTimeout(deadlineTimer);
                init.signal?.removeEventListener("abort", onAbort);
            });
            settled = true;
            resolve({
                status: r.statusCode ?? 0,
                headers: r.headers,
                body: r,
            });
        });
        req.end();
    });
}

export function makeGet(net: NetOptions = {}): Get {
    return async (url, init = {}) => {
        const deadlineAt = Date.now() + (init.deadlineMs ?? defaultDeadlineMs);
        let current = checkUrl(url, net.allowInsecure);
        for (let i = 0; i <= maxRedirects; i++) {
            const res = await once(current, init, net, deadlineAt);
            const loc = res.headers.location;
            if (
                res.status >= 300 &&
                res.status < 400 &&
                res.status !== 304 &&
                loc
            ) {
                res.body.destroy();
                current = checkUrl(
                    new URL(loc, current).toString(),
                    net.allowInsecure,
                );
                continue;
            }
            return res;
        }
        throw new Error(`too many redirects fetching ${url}`);
    };
}

export async function readCapped(
    res: HttpResponse,
    max: number,
): Promise<Buffer> {
    const parts: Buffer[] = [];
    let n = 0;
    for await (const chunk of res.body) {
        n += (chunk as Buffer).length;
        if (n > max) {
            res.body.destroy();
            throw new Error(`response is larger than ${max} bytes`);
        }
        parts.push(chunk as Buffer);
    }
    return Buffer.concat(parts);
}
