import * as path from "node:path";
import { checkEnv } from "./check-env.mjs";

const pkgDir = path.resolve(import.meta.dirname, "..");
const problems = checkEnv(pkgDir, process.env);
if (problems.length > 0) {
    console.error(`refusing to package: ${problems.join("; ")}`);
    process.exit(1);
}
