import { randomBytes } from "node:crypto";
import * as fs from "node:fs/promises";
import * as path from "node:path";

type Files = Pick<typeof fs, "rename" | "lstat" | "rm">;

export async function publishPackage(
    pkg: string,
    target: string,
    files: Files = fs,
): Promise<void> {
    let exists = true;
    try {
        await files.lstat(target);
    } catch (err) {
        if ((err as NodeJS.ErrnoException).code !== "ENOENT") throw err;
        exists = false;
    }
    const backup = path.join(
        path.dirname(target),
        `.recovery-${path.basename(target)}-${randomBytes(4).toString("hex")}`,
    );
    if (exists) await files.rename(target, backup);
    try {
        await files.rename(pkg, target);
    } catch (err) {
        if (exists) {
            try {
                await files.rename(backup, target);
            } catch (restore) {
                throw new Error(
                    `could not install ${target}: ${err}; previous package remains at ${backup} (${restore})`,
                );
            }
        }
        throw err;
    }
    if (exists) {
        // A cleanup failure must not turn a completed installation into a failed update.
        await files
            .rm(backup, { recursive: true, force: true })
            .catch(() => {});
    }
}
