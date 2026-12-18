import * as fs from "node:fs/promises";
import * as path from "node:path";

export async function findOnPath(
    name: string,
    pathEnv: string | undefined = process.env.PATH,
    windows: boolean = process.platform === "win32",
): Promise<string | undefined> {
    const exts =
        windows && !name.toLowerCase().endsWith(".exe") ? [".exe"] : [""];
    for (const dir of (pathEnv ?? "").split(path.delimiter)) {
        if (dir === "") {
            continue;
        }
        for (const ext of exts) {
            const candidate = path.join(dir, name + ext);
            try {
                const st = await fs.stat(candidate);
                if (!st.isFile()) {
                    continue;
                }
                if (!windows) {
                    await fs.access(candidate, fs.constants.X_OK);
                }
                return candidate;
            } catch {}
        }
    }
    return undefined;
}
