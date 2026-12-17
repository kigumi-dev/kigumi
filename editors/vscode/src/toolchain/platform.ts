import { assetStamp, type BuildId } from "./buildid";

export interface Platform {
    os: string;
    arch: string;
}

const oses: Record<string, string> = {
    darwin: "darwin",
    linux: "linux",
    win32: "windows",
};

const arches: Record<string, string> = {
    x64: "amd64",
    arm64: "arm64",
    ia32: "386",
    arm: "arm",
    riscv64: "riscv64",
};

export function currentPlatform(
    platform: string = process.platform,
    arch: string = process.arch,
): Platform | undefined {
    const os = oses[platform];
    const goArch = arches[arch];
    return os && goArch ? { os, arch: goArch } : undefined;
}

export function assetName(build: BuildId, p: Platform): string {
    return `kigumi_${assetStamp(build)}_${p.os}_${p.arch}.tar.gz`;
}

export function binaryName(p: Platform): string {
    return p.os === "windows" ? "kigumi.exe" : "kigumi";
}
