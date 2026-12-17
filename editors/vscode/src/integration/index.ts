import * as assert from "node:assert/strict";
import * as path from "node:path";
import * as vscode from "vscode";

export async function run(): Promise<void> {
    const folder = vscode.workspace.workspaceFolders?.[0];
    assert.ok(folder);
    const extension = vscode.extensions.getExtension("kigumi.kigumi-vscode");
    assert.ok(extension);
    await extension.activate();
    assert.equal(extension.isActive, true);
    const file = vscode.Uri.file(path.join(folder.uri.fsPath, "main.kg"));
    await vscode.workspace.fs.writeFile(
        file,
        Buffer.from(
            "fn answer() -> Int { 42 }\nfn main() { print answer() }\n",
        ),
    );
    const doc = await vscode.workspace.openTextDocument(file);
    await vscode.window.showTextDocument(doc);
    assert.equal(doc.languageId, "kigumi");
    const symbols = async () => {
        const result = await vscode.commands.executeCommand<
            vscode.DocumentSymbol[]
        >("vscode.executeDocumentSymbolProvider", file);
        assert.ok(
            result?.some((symbol) => symbol.name.includes("answer")),
            JSON.stringify(result),
        );
    };
    await symbols();
    await Promise.all([
        vscode.commands.executeCommand("kigumi.restartServer"),
        vscode.commands.executeCommand("kigumi.restartServer"),
    ]);
    await symbols();
    const diagnostics = new Promise<void>((resolve, reject) => {
        const timer = setTimeout(() => {
            listener.dispose();
            reject(
                new Error("the language server did not report an invalid name"),
            );
        }, 15_000);
        const listener = vscode.languages.onDidChangeDiagnostics((event) => {
            if (
                event.uris.some((uri) => uri.toString() === file.toString()) &&
                vscode.languages
                    .getDiagnostics(file)
                    .some(
                        (diagnostic) =>
                            diagnostic.severity ===
                            vscode.DiagnosticSeverity.Error,
                    )
            ) {
                clearTimeout(timer);
                listener.dispose();
                resolve();
            }
        });
    });
    const edit = new vscode.WorkspaceEdit();
    edit.replace(
        file,
        new vscode.Range(0, 0, doc.lineCount, 0),
        "fn main() { unknownName() }\n",
    );
    assert.equal(await vscode.workspace.applyEdit(edit), true);
    await diagnostics;
    console.log(
        JSON.stringify({
            vscode: vscode.version,
            node: process.versions.node,
            activation: true,
            documentSymbols: true,
            overlappingRestarts: true,
            diagnostics: true,
        }),
    );
}
