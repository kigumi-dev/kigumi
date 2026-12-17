export const settings = new Map<string, unknown>();
export const messages: string[] = [];
export const ui = {
    information: async (_message: string): Promise<string | undefined> =>
        undefined,
    warning: async (_message: string): Promise<string | undefined> => undefined,
    pick: async (items: readonly unknown[]): Promise<unknown> => items[0],
};

export function reset(): void {
    settings.clear();
    messages.length = 0;
    ui.information = async () => undefined;
    ui.warning = async () => undefined;
    ui.pick = async (items) => items[0];
}

export const workspace = {
    isTrusted: true,
    workspaceFolders: undefined,
    getConfiguration: (_section: string) => ({
        get: (key: string) => settings.get(key),
        inspect: (key: string) => ({ globalValue: settings.get(key) }),
        update: async (key: string, value: unknown) => {
            settings.set(key, value);
        },
    }),
};
export const StatusBarAlignment = { Right: 2 };
export const ProgressLocation = { Notification: 15 };
export const ConfigurationTarget = { Global: 1 };
export const window = {
    createStatusBarItem: () => ({ show() {}, hide() {}, dispose() {} }),
    showInformationMessage: async (message: string) => {
        messages.push(message);
        return ui.information(message);
    },
    showWarningMessage: async (message: string) => {
        messages.push(message);
        return ui.warning(message);
    },
    showErrorMessage: async (message: string) => {
        messages.push(message);
    },
    showQuickPick: (items: readonly unknown[]) => ui.pick(items),
    withProgress: async (
        _options: unknown,
        run: (progress: unknown, token: unknown) => Promise<unknown>,
    ) =>
        run(
            { report() {} },
            {
                isCancellationRequested: false,
                onCancellationRequested: () => ({ dispose() {} }),
            },
        ),
};
export const commands = { executeCommand: async () => {} };
export const env = { openExternal: async () => true };
export const Uri = { parse: (value: string) => value };
