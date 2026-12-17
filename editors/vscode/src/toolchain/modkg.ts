interface Token {
    text: string;
    string: boolean;
}

export function parseModCompat(source: string): string | undefined {
    const tokens = manifestTokens(source);
    let record = "";
    let depth = 0;
    let compat: string | undefined;
    for (let i = 0; i < tokens.length; i++) {
        const token = tokens[i];
        if (token.string) {
            continue;
        }
        if (token.text === "{") {
            if (depth === 0) {
                record = tokens[i - 1]?.string ? "" : tokens[i - 1]?.text;
            }
            depth++;
        } else if (token.text === "}") {
            if (--depth === 0 && record === "Module") {
                return compat;
            }
        } else if (
            depth === 1 &&
            record === "Module" &&
            token.text === "kigumi"
        ) {
            if (tokens[i + 1]?.text === ":" && tokens[i + 2]?.string) {
                const value = tokens[i + 2].text;
                compat = /^\d+(\.\d+)*$/.test(value) ? value : undefined;
            }
        }
    }
    return undefined;
}

function manifestTokens(source: string): Token[] {
    const tokens: Token[] = [];
    for (let i = 0; i < source.length; ) {
        if (/\s/.test(source[i])) {
            i++;
        } else if (source[i] === "#" || source.startsWith("//", i)) {
            while (i < source.length && !/[\r\n]/.test(source[i])) {
                i++;
            }
        } else if (source.startsWith("/*", i)) {
            i += 2;
            let depth = 1;
            while (i < source.length && depth > 0) {
                if (source.startsWith("/*", i)) {
                    depth++;
                    i += 2;
                } else if (source.startsWith("*/", i)) {
                    depth--;
                    i += 2;
                } else {
                    i++;
                }
            }
        } else if (source[i] === '"') {
            const start = ++i;
            while (i < source.length && source[i] !== '"') {
                i += source[i] === "\\" ? 2 : 1;
            }
            tokens.push({ text: source.slice(start, i), string: true });
            i++;
        } else {
            const word = /^[A-Za-z_][A-Za-z_0-9]*/.exec(source.slice(i));
            const text = word?.[0] ?? source[i];
            tokens.push({ text, string: false });
            i += text.length;
        }
    }
    return tokens;
}
