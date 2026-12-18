export class CancelledError extends Error {
    constructor(message = "cancelled", options?: { cause?: unknown }) {
        super(message, options);
        this.name = "CancelledError";
    }
}

// Distinguishes real cancellations from compiler output that merely contains
// cancellation-like text. AbortSignal.throwIfAborted throws an AbortError
// (either DOMException or an Error named AbortError).
export function isCancelled(err: unknown, seen = new Set<unknown>()): boolean {
    if (err instanceof CancelledError) return true;
    if (typeof err !== "object" || err === null) return false;
    if (seen.has(err)) return false;
    seen.add(err);
    const value = err as {
        name?: unknown;
        code?: unknown;
        cause?: unknown;
    };
    if (value.name === "AbortError" || value.code === "ABORT_ERR") {
        return true;
    }
    return value.cause !== undefined && isCancelled(value.cause, seen);
}
