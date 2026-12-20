import type { Stats } from "node:fs";
import * as fs from "node:fs/promises";
import * as path from "node:path";

export const recipeName = ".kigumi-toolchain-build.json";
const maxRecipeBytes = 64 << 10;
const variables = new Set(["source", "work", "cache", "output", "os", "arch"]);
const protectedEnv = new Set([
    "GOTOOLCHAIN",
    "GOCACHE",
    "GOMODCACHE",
    "GOPATH",
    "GOTMPDIR",
    "GOWORK",
    "GOENV",
    "GOFLAGS",
    "GOOS",
    "GOARCH",
    "PATH",
]);

export interface BuildStep {
    tool: string;
    args: string[];
    cwd?: string;
    env?: Record<string, string>;
}

export interface BuildRecipe {
    formatVersion: 1;
    tools: string[];
    steps: BuildStep[];
}

export interface RecipeContext {
    source: string;
    work: string;
    cache: string;
    output: string;
    os: string;
    arch: string;
}

export interface ResolvedBuildStep extends BuildStep {
    cwd: string;
    env: Record<string, string>;
}

function object(value: unknown): Record<string, unknown> {
    if (!value || typeof value !== "object" || Array.isArray(value)) {
        throw new Error("build recipe: expected an object");
    }
    return value as Record<string, unknown>;
}

function template(value: unknown): string {
    if (typeof value !== "string" || value.includes("\0")) {
        throw new Error("build recipe: expected a string without NUL bytes");
    }
    for (const match of value.matchAll(/\$\{([^}]*)\}/g)) {
        if (!variables.has(match[1])) {
            throw new Error(`build recipe: unknown variable ${match[0]}`);
        }
    }
    return value;
}

function parseStep(raw: unknown, tools: string[]): BuildStep {
    const step = object(raw);
    if (typeof step.tool !== "string" || !tools.includes(step.tool)) {
        throw new Error("build recipe: each step must name a declared tool");
    }
    if (!Array.isArray(step.args) || step.args.length > 256) {
        throw new Error(
            "build recipe: step args must be an array of up to 256 strings",
        );
    }
    const env: Record<string, string> = {};
    for (const [name, value] of Object.entries(
        step.env === undefined ? {} : object(step.env),
    )) {
        if (
            !/^[A-Za-z_][A-Za-z0-9_]*$/.test(name) ||
            protectedEnv.has(name.toUpperCase())
        ) {
            throw new Error(
                `build recipe: environment variable ${name} is reserved or invalid`,
            );
        }
        env[name] = template(value);
    }
    return {
        tool: step.tool,
        args: step.args.map(template),
        cwd: step.cwd === undefined ? undefined : template(step.cwd),
        env,
    };
}

export function parseBuildRecipe(text: string): BuildRecipe {
    if (Buffer.byteLength(text) > maxRecipeBytes) {
        throw new Error("build recipe is too large");
    }
    const recipe = object(JSON.parse(text));
    if (recipe.formatVersion !== 1) {
        throw new Error(
            `unsupported build recipe formatVersion ${JSON.stringify(recipe.formatVersion)}; update the Kigumi extension`,
        );
    }
    if (
        !Array.isArray(recipe.tools) ||
        recipe.tools.length > 16 ||
        recipe.tools.some(
            (tool) =>
                typeof tool !== "string" ||
                !/^[A-Za-z0-9][A-Za-z0-9._+-]*$/.test(tool),
        ) ||
        new Set(recipe.tools).size !== recipe.tools.length
    ) {
        throw new Error(
            "build recipe: tools must be unique executable names (up to 16)",
        );
    }
    if (
        !Array.isArray(recipe.steps) ||
        recipe.steps.length < 1 ||
        recipe.steps.length > 32
    ) {
        throw new Error("build recipe: expected between 1 and 32 steps");
    }
    const tools = recipe.tools as string[];
    return {
        formatVersion: 1,
        tools,
        steps: recipe.steps.map((step) => parseStep(step, tools)),
    };
}

export async function loadBuildRecipe(
    sourceRoot: string,
): Promise<BuildRecipe> {
    const file = path.join(sourceRoot, recipeName);
    let stat: Stats;
    try {
        stat = await fs.lstat(file);
    } catch (err) {
        if ((err as NodeJS.ErrnoException).code === "ENOENT") {
            throw new Error(
                `this commit has no ${recipeName}; use a published binary or build it manually`,
            );
        }
        throw err;
    }
    if (!stat.isFile() || stat.size > maxRecipeBytes) {
        throw new Error(
            "build recipe must be a regular file of at most 64 KiB",
        );
    }
    return parseBuildRecipe(await fs.readFile(file, "utf8"));
}

function within(root: string, value: string): boolean {
    const rel = path.relative(root, value);
    return (
        rel === "" ||
        (!path.isAbsolute(rel) &&
            rel !== ".." &&
            !rel.startsWith(`..${path.sep}`))
    );
}

export function resolveBuildStep(
    step: BuildStep,
    context: RecipeContext,
): ResolvedBuildStep {
    const expand = (text: string) =>
        text.replace(
            /\$\{([^}]*)\}/g,
            (_, key: keyof RecipeContext) => context[key],
        );
    const cwd = path.resolve(context.source, expand(step.cwd ?? "${source}"));
    if (!within(context.source, cwd) && !within(context.work, cwd)) {
        throw new Error(
            "build recipe: step cwd must stay inside the source or work directory",
        );
    }
    return {
        tool: step.tool,
        args: step.args.map(expand),
        cwd,
        env: Object.fromEntries(
            Object.entries(step.env ?? {}).map(([key, value]) => [
                key,
                expand(value),
            ]),
        ),
    };
}
