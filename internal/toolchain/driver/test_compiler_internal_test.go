package driver

import (
	"os"
	"path/filepath"

	buildconfig "kigumi/internal/toolchain/config"
)

func internalTestCompiler() buildconfig.CompilerOptions {
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	cache, _ := os.UserCacheDir()
	return buildconfig.CompilerOptions{Host: buildconfig.HostTarget(), CacheDir: cache, Cwd: cwd, PathDirs: filepath.SplitList(os.Getenv("PATH")), Home: home, CC: os.Getenv("KIGUMI_CC")}
}
