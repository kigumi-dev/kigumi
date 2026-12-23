package driver

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	buildconfig "kigumi/internal/toolchain/config"
)

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func androidSysrootTriple(arch string) string {
	switch arch {
	case "arm64":
		return "aarch64-linux-android"
	case "amd64":
		return "x86_64-linux-android"
	}
	return ""
}

func sysrootIncludeFlags(t buildconfig.Target, path string) []string {
	if path == "" {
		return nil
	}
	switch t.OS {
	case "ios":
		flags := []string{"-I" + filepath.Join(path, "usr", "include")}
		if fw := filepath.Join(path, "System", "Library", "Frameworks"); dirExists(fw) {
			flags = append(flags, "-F"+fw)
		}
		return flags
	case "android":
		flags := []string{"-I" + filepath.Join(path, "usr", "include")}
		if triple := androidSysrootTriple(t.Arch); triple != "" {
			if archDir := filepath.Join(path, "usr", "include", triple); dirExists(archDir) {
				flags = append(flags, "-I"+archDir)
			}
		}
		return flags
	}
	return nil
}

// sysrootFlags adds explicit -I/-F beside the sysroot flag because zig cc does not pass the sysroot to cc1 for cross targets.
func sysrootFlags(t buildconfig.Target, path string) []string {
	if path == "" {
		return nil
	}
	includes := sysrootIncludeFlags(t, path)
	switch t.OS {
	case "ios":
		return append([]string{"-isysroot", path}, includes...)
	case "android":
		return append([]string{"--sysroot", path}, includes...)
	}
	return []string{"--sysroot", path}
}

func hasSysrootFlag(flags []string) bool {
	for _, f := range flags {
		if f == "--sysroot" || strings.HasPrefix(f, "--sysroot=") || f == "-isysroot" || strings.HasPrefix(f, "-isysroot=") {
			return true
		}
	}
	return false
}

// withCompilerSysroot applies KIGUMI_SYSROOT to mobile targets only, so it cannot leak into a host artifact of the same build graph.
func withCompilerSysroot(o buildconfig.CompilerOptions, t buildconfig.Target, cflags []string) []string {
	if o.Sysroot == "" || !t.Mobile() || hasSysrootFlag(cflags) {
		return cflags
	}
	return append(sysrootFlags(t, o.Sysroot), cflags...)
}

func sysrootFromFlags(flags []string) string {
	for i, f := range flags {
		switch {
		case (f == "--sysroot" || f == "-isysroot") && i+1 < len(flags):
			return flags[i+1]
		case strings.HasPrefix(f, "--sysroot="):
			return strings.TrimPrefix(f, "--sysroot=")
		case strings.HasPrefix(f, "-isysroot="):
			return strings.TrimPrefix(f, "-isysroot=")
		}
	}
	return ""
}

// checkMobileSysroot fails before the C compiler runs, which would only report a missing libc header.
func checkMobileSysroot(t buildconfig.Target, cflags []string) error {
	if !t.MobileHosted() {
		return nil
	}
	root := sysrootFromFlags(cflags)
	if root == "" || !dirExists(filepath.Join(root, "usr", "include")) {
		return fmt.Errorf("KIGUMI_SYSROOT is not set or does not contain usr/include; point it at the NDK sysroot (Android) or the Xcode iPhoneOS/iPhoneSimulator SDK (iOS)")
	}
	return nil
}
