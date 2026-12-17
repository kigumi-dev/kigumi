export function satisfiesCompat(
    have: string | undefined,
    required: string | undefined,
): boolean {
    if (!required) {
        return true;
    }
    if (
        !have ||
        !/^\d+(\.\d+)*$/.test(have) ||
        !/^\d+(\.\d+)*$/.test(required)
    ) {
        return false;
    }
    const a = have.split(".").map(BigInt);
    const b = required.split(".").map(BigInt);
    for (let i = 0; i < Math.max(a.length, b.length); i++) {
        const left = a[i] ?? 0n;
        const right = b[i] ?? 0n;
        if (left !== right) {
            return left > right;
        }
    }
    return true;
}
