import { lstatSync } from "node:fs";
import * as path from "node:path";

// A node_modules symlink makes a stray package-manager run rewrite the
// directory it points to, so refuse to package from such a tree.
export function checkEnv(pkgDir, env) {
    const problems = [];
    try {
        if (lstatSync(path.join(pkgDir, "node_modules")).isSymbolicLink()) {
            problems.push("node_modules is a symlink");
        }
    } catch {}
    const init = env.INIT_CWD;
    if (init) {
        const dir = path.resolve(init);
        const root = path.resolve(pkgDir, "..", "..");
        if (dir !== path.resolve(pkgDir) && dir !== root) {
            problems.push(
                `run from editors/vscode or the repository root, not ${dir}`,
            );
        }
    }
    return problems;
}
