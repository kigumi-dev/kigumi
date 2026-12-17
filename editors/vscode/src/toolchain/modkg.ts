// Same pattern as the compiler's own mod.kg reader.
export function parseModCompat(source: string): string | undefined {
    const m = /kigumi:\s*"([^"]*)"/.exec(source);
    return m?.[1] ? m[1] : undefined;
}
