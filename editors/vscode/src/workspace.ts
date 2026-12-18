import * as vscode from "vscode";

export function dependencyWorkspaceOptions(): {
    workspaceFile: string;
    noLocal: boolean;
} {
    const config = vscode.workspace.getConfiguration("kigumi");
    return {
        workspaceFile: vscode.workspace.isTrusted
            ? config.get<string>("workspaceFile") || ""
            : "",
        noLocal: vscode.workspace.isTrusted
            ? config.get<boolean>("workspaceNoLocal") || false
            : false,
    };
}
