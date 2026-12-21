package module

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"kigumi/internal/base/fsx"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	buildconfig "kigumi/internal/toolchain/config"
)

const revisionManifestsDir = ".kigumi-manifests"

func revisionManifestPath(root string, r ResolvedRevision) string {
	return filepath.Join(root, LockSourceID(r.Request.Source), r.Commit.Algorithm.String(), r.Commit.Hex+".kg")
}

func RevisionManifestCache(o buildconfig.CompilerOptions, r ResolvedRevision) (string, error) {
	root, err := CacheModulesDir(o)
	if err != nil {
		return "", err
	}
	return revisionManifestPath(filepath.Join(root, "manifests"), r), nil
}

func StoreRevisionManifest(o buildconfig.CompilerOptions, r ResolvedRevision) error {
	if LockBytesDigest(r.ManifestData) != r.Manifest {
		return fmt.Errorf("%s: revision manifest digest mismatch", r.Request.Source.Name)
	}
	path, err := RevisionManifestCache(o, r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil {
		if LockBytesDigest(old) != r.Manifest {
			return fmt.Errorf("%s: cached revision manifest differs from its recorded digest; remove %s and run `kigumi get`", r.Request.Source.Name, path)
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return fsx.WriteFileAtomic(path, r.ManifestData, 0o644)
}

func readRevisionManifest(o buildconfig.CompilerOptions, local Local, r Require, dir string) (ModFile, bool, error) {
	if r.Revision == nil {
		return ReadModFile(dir)
	}
	path, err := RevisionManifestCache(o, *r.Revision)
	if err != nil {
		return ModFile{}, false, err
	}
	if local.Vendor != "" {
		path = revisionManifestPath(filepath.Join(local.Vendor, revisionManifestsDir), *r.Revision)
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && dir != "" {
		path = filepath.Join(dir, ManifestName)
		data, err = os.ReadFile(path)
	}
	if errors.Is(err, os.ErrNotExist) {
		return ModFile{}, false, &MissingError{Require: r}
	}
	if err != nil {
		return ModFile{}, false, err
	}
	if LockBytesDigest(data) != r.Revision.Manifest {
		return ModFile{}, false, fmt.Errorf("dependency %s %s: cached manifest differs from its recorded revision; remove the cache entry and run `kigumi get`", DescribeRequire(r), r.Version)
	}
	file := token.NewFile(path, data)
	mf, ds := ParseModFile(file)
	if d, ok := diag.FirstError(ds); ok {
		return ModFile{}, false, fmt.Errorf("dependency %s: %s", DescribeRequire(r), diag.RenderAll(file, []diag.Diagnostic{d}))
	}
	return mf, true, nil
}

func copyRevisionManifests(o buildconfig.CompilerOptions, dst string, lock Lock) error {
	for _, r := range lock.Resolutions {
		source, err := RevisionManifestCache(o, r)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(source)
		if errors.Is(err, os.ErrNotExist) {
			dir, dirErr := CacheDir(o, WithResolvedRevision(Require{Name: r.Request.Source.Name, URL: r.Request.Source.URL}, r))
			if dirErr != nil {
				return dirErr
			}
			data, err = os.ReadFile(filepath.Join(dir, ManifestName))
		}
		if err != nil {
			return err
		}
		if LockBytesDigest(data) != r.Manifest {
			return fmt.Errorf("%s: revision manifest digest mismatch", r.Request.Source.Name)
		}
		target := revisionManifestPath(filepath.Join(dst, revisionManifestsDir), r)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
