import assert from "node:assert/strict";
import { test } from "node:test";
import { dependencyWorkspaceOptions } from "../workspace";
import { reset, settings, workspace } from "./support/vscode";

test("dependency workspace is explicit and separate from toolchain selection", () => {
    reset();
    workspace.isTrusted = true;
    assert.deepEqual(dependencyWorkspaceOptions(), {
        workspaceFile: "",
        noLocal: false,
    });
    settings.set("toolchain.version", "abcdef012345");
    settings.set("workspaceFile", "workspace.kg");
    settings.set("workspaceNoLocal", true);
    assert.deepEqual(dependencyWorkspaceOptions(), {
        workspaceFile: "workspace.kg",
        noLocal: true,
    });
    assert.equal(settings.get("toolchain.version"), "abcdef012345");
});

test("untrusted folders do not activate a dependency workspace", () => {
    reset();
    settings.set("workspaceFile", "workspace.kg");
    settings.set("workspaceNoLocal", true);
    workspace.isTrusted = false;
    try {
        assert.deepEqual(dependencyWorkspaceOptions(), {
            workspaceFile: "",
            noLocal: false,
        });
    } finally {
        workspace.isTrusted = true;
    }
});
