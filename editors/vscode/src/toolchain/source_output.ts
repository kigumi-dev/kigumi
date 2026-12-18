export const sourceOutputLimit = 64 * 1024;

function utf8Prefix(text: string, limit: number): string {
    const bytes = Buffer.from(text);
    if (bytes.length <= limit) return text;
    let end = limit;
    while (end > 0 && (bytes[end] & 0xc0) === 0x80) end--;
    return bytes.subarray(0, end).toString("utf8");
}

export class SourceOutputTail {
    text = "";

    append(text: string): void {
        const bytes = Buffer.from(this.text + text);
        let start = Math.max(0, bytes.length - sourceOutputLimit);
        while (start < bytes.length && (bytes[start] & 0xc0) === 0x80) start++;
        this.text = bytes.subarray(start).toString("utf8");
    }
}

export function limitSourceOutput(
    output: ((text: string) => void) | undefined,
): (text: string) => void {
    const marker = "\n[build output truncated]\n";
    let remaining = sourceOutputLimit - Buffer.byteLength(marker);
    let truncated = false;
    return (text) => {
        if (!output || truncated || text === "") return;
        if (Buffer.byteLength(text) <= remaining) {
            remaining -= Buffer.byteLength(text);
            output(text);
            return;
        }
        truncated = true;
        output(utf8Prefix(text, remaining) + marker);
    };
}
