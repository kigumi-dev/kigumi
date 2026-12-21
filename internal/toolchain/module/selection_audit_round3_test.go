package module_test

import (
	"errors"
	"reflect"
	"testing"

	"kigumi/internal/toolchain/module"
)

func TestSelectionStableUnderRootRequireOrder(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	putManifest(t, "p", "v1.0.0", "Require { name: \"m\", version: \"v1.1.0\" }\n")
	putManifest(t, "q", "v1.0.0", "Require { name: \"r\", version: \"v1.0.0\" }\n")
	putManifest(t, "r", "v1.0.0", "Require { name: \"m\", version: \"v1.9.0\" }\n")
	putManifest(t, "m", "v1.1.0", "Require { name: \"z\", version: \"v1.9.0\" }\n")
	putManifest(t, "m", "v1.9.0", "Require { name: \"z\", version: \"v1.0.0\" }\n")
	putManifest(t, "z", "v1.0.0", "")
	putManifest(t, "z", "v1.9.0", "")
	var prior map[string]module.Require
	for _, order := range [][]string{{"p", "q"}, {"q", "p"}, {"p", "q"}} {
		var reqs []module.Require
		for _, name := range order {
			reqs = append(reqs, module.Require{Name: name, Version: "v1.0.0"})
		}
		sel, err := module.SelectVersions(testCompiler(), module.ModFile{Name: "app", Requires: reqs}, module.Local{})
		if err != nil {
			t.Fatal(err)
		}
		if sel.Requires["m"].Version != "v1.9.0" || sel.Requires["z"].Version != "v1.0.0" {
			t.Fatalf("order %v selected m=%s z=%s", order, sel.Requires["m"].Version, sel.Requires["z"].Version)
		}
		if prior != nil && !reflect.DeepEqual(prior, sel.Requires) {
			t.Fatalf("root Require order changed selection: before=%+v after=%+v", prior, sel.Requires)
		}
		prior = sel.Requires
	}
}

func TestRangeAcceptsBuildMetadataRevision(t *testing.T) {
	rng, err := module.ParseVersionRange("^1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	pseudo, err := module.ParseCanonicalVersion("v1.4.1-0.20261221000000-abcdef123456")
	if err != nil {
		t.Fatal(err)
	}
	rev := &module.ResolvedRevision{Request: module.RevisionRequest{Version: "v1.4.0+build.1"}, Version: pseudo}
	if !module.RangeAcceptsRevision(rng, pseudo.String(), rev) {
		t.Fatal("range rejected the build-metadata tag evidence behind the canonical pseudo-version")
	}
	if module.RangeAcceptsRevision(rng, pseudo.String(), nil) {
		t.Fatal("range accepted a pseudo-version without tag evidence")
	}
}

func TestFutureLockFormatWinsOverUnknownResolver(t *testing.T) {
	src := []byte(`ModuleLock { format: "3", resolver: "ordered-v2", inputs: "` + lockDigest('1') + `" }` + "\n")
	_, err := module.DecodeLock("mod.lock.kg", module.LockKindModule, src)
	if !errors.Is(err, module.ErrLockUnsupportedFormat) || !errors.Is(err, module.ErrLockFutureFormat) {
		t.Fatalf("future lock error = %v, want unsupported future format", err)
	}
	if errors.Is(err, module.ErrLockUnknownResolver) {
		t.Fatalf("future lock was classified as an unknown resolver: %v", err)
	}
	if module.LockRegenerable(err) {
		t.Fatal("future lock must remain non-regenerable")
	}
	old := []byte(`ModuleLock { format: "2", resolver: "ordered-v2", inputs: "` + lockDigest('1') + `" }` + "\n")
	_, err = module.DecodeLock("mod.lock.kg", module.LockKindModule, old)
	if !errors.Is(err, module.ErrLockUnknownResolver) || !module.LockRegenerable(err) {
		t.Fatalf("format-2 unknown resolver = %v, regenerable=%v", err, module.LockRegenerable(err))
	}
}
