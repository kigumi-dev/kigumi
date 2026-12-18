package acquire_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/module/acquire"
	"kigumi/internal/toolchain/module/vcs"
)

func TestAcquireCancellationStopsGit(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	called := false
	r := module.Require{Name: "github.com/fixture/lib", Version: "v1.0.0", URL: "file://" + t.TempDir()}
	_, err = acquire.Run(acquire.Options{
		Context:  ctx,
		Compiler: buildconfig.CompilerOptions{CacheDir: t.TempDir()},
		Git: vcs.Git{Env: os.Environ(), Look: func(string) (string, error) {
			called = true
			cancel()
			return git, nil
		}},
		Kind:   module.LockKindWorkspace,
		Inputs: module.LockInputsDigest(module.LockResolverOrderedV1, nil, nil),
		Select: func(resolve module.VersionResolver) (*module.Selection, error) {
			_, err := resolve(r)
			return nil, err
		},
	})
	if !called || !errors.Is(err, context.Canceled) {
		t.Fatalf("git cancellation: called=%v err=%v", called, err)
	}
}
