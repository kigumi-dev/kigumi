package driver

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/policy"
)

// stdUnitDefault says whether a load that checks every std body shares the std unit; a one-shot command turns it off.
var stdUnitDefault atomic.Bool

func init() { stdUnitDefault.Store(true) }

// SetStdUnitDefault sets whether loads that do not say otherwise use the shared std unit.
func SetStdUnitDefault(on bool) { stdUnitDefault.Store(on) }

// loadModule indexes every package under root (or, under ScriptOnly, only the entry file) and the std stubs, then parses the packages the root set reaches. Parse diagnostics stay on each Tree; loading itself only fails on I/O.
func loadModule(root string, opts LoadOptions) (*Module, error) {
	if filepath.Base(opts.Entry) == module.WorkspaceFileName {
		return nil, fmt.Errorf("workspace.kg is a configuration file, not an entry; use kigumi workspace list or rename an ordinary source file")
	}
	packageDir := cleanArtifactDir(opts.PackageDir)
	if packageDir != "" && opts.Entry == "" && opts.RootDirs == nil {
		opts.RootDirs = []string{packageDir}
	}
	entry := opts.Entry
	if entry != "" {
		entry = filepath.ToSlash(entry)
	}
	stdUnit := opts.StdRoot != "" && !opts.NoStdUnit && (opts.StdUnit || stdUnitDefault.Load() && !opts.LazyStd) && sem.StdUnitEnabled()
	m := &Module{
		Root:          root,
		Entry:         entry,
		ExplicitEntry: opts.Entry != "",
		overlay:       normalizeOverlay(opts.Compiler, opts.Overlay),
		Packages:      map[string]*Package{},
		local:         module.Local{Replaces: map[string]string{}},
		target:        opts.Target,
		sizeMin:       opts.SizeMin,
		deny:          opts.Deny,
		ceiling:       opts.Ceiling,
		artifactName:  opts.ArtifactName,
		explicitZig:   opts.ZigPath,
		zigHome:       opts.ZigHome,
		zigIndexURL:   opts.ZigIndexURL,
		zigPublicKey:  opts.ZigPublicKey,
		offline:       opts.Offline,
		zigNotice:     opts.ZigNotice,
		verifyPasses:  opts.VerifyPasses,
		rootDirs:      opts.RootDirs,
		rootImports:   opts.RootImports,
		targetPkgDir:  packageDir,
		allPackages:   opts.AllPackages,
		allOwn:        opts.AllOwnPackages,
		displayPrefix: opts.DisplayPrefix,
		deferred:      opts.DeferParse,
		unitCheck:     opts.UnitCheck,
		lazyStd:       opts.LazyStd && !stdUnit,
		stdUnit:       stdUnit,
		test:          opts.Test,
		keyEntry:      opts.Entry,
		keyExplicit:   opts.Entry != "",
		fileOrder:     opts.FileOrder,
		compiler:      opts.Compiler,
		opts:          opts,
		headers:       headerLibc{opts: opts},
	}
	m.index = newPkgIndex(indexCacheDirectory(opts), root, opts.Compiler, time.Now)
	m.pkgCache = newPackageCache(opts.PackageCache)
	if m.target.OS == "" {
		m.target = m.compiler.HostOrAmbient()
	}
	if m.target.Unverified() {
		m.Violations = append(m.Violations, policy.UnverifiedTargetViolation(m.target.Triple))
	}
	mf, hasMod, err := readRootManifest(root, opts)
	if err != nil {
		return nil, err
	}
	m.Name, m.Manifest = mf.Name, mf
	// A mod.kg always keeps package=directory; ScriptOnly is only for a manifest-less load.
	m.scriptOnly = opts.ScriptOnly && !hasMod
	if m.scriptOnly && opts.Entry == "" {
		return nil, fmt.Errorf("a script-only load needs an entry file")
	}
	if m.scriptOnly {
		if err := m.indexScript(root, opts.Entry); err != nil {
			return nil, err
		}
	} else {
		skip := m.skipper(root, opts)
		if err := m.indexTree(root, m.Name, false, opts.Test, skip); err != nil {
			return nil, err
		}
	}
	// A script's manifest records live in a parsed file; a module's manifest is mod.kg.
	if !m.deferred || !hasMod {
		if err := m.parseReachable(); err != nil {
			return nil, err
		}
		if err := m.scriptManifest(hasMod); err != nil {
			return nil, err
		}
	}
	if err := m.addNative(root, m.Name, m.Manifest); err != nil {
		return nil, err
	}
	if !opts.NoLocal && opts.Workspace == nil && opts.Validation == nil {
		if m.local, err = module.ReadLocal(opts.Compiler, root); err != nil {
			return nil, err
		}
		if err := m.checkLocalReplace(opts.Policy); err != nil {
			return nil, err
		}
	}
	// A vendored tree is part of the checkout, not a local override: it applies
	// under --no-local too, and pins what the build compiles.
	if opts.Workspace == nil && opts.Validation == nil {
		if m.local, err = m.local.WithVendor(root); err != nil {
			return nil, err
		}
	}
	if !opts.NoDeps && opts.Workspace != nil {
		if err := m.loadWorkspaceDeps(opts); err != nil {
			return nil, err
		}
	}
	if !opts.NoDeps && opts.Workspace == nil {
		var lock module.Lock
		if opts.Validation != nil {
			lock = opts.Validation.lock
		} else {
			lock, err = module.ReadLock(root)
			if err != nil {
				return nil, err
			}
		}
		enforceLock := true
		if m.ScriptFile != "" && opts.Validation == nil {
			scriptLock := filepath.Join(root, filepath.FromSlash(m.ScriptFile)) + ".lock.kg"
			if _, statErr := os.Stat(scriptLock); statErr != nil {
				if len(m.Manifest.Requires) > 0 {
					v := policy.UnlockedScriptViolation(m.ScriptFile, filepath.ToSlash(scriptLock))
					if opts.Policy.Dependency == policy.DependencyLocked {
						return nil, policy.Error(v)
					}
					m.Violations = append(m.Violations, v)
				}
				enforceLock = false
			} else if lock, err = module.ReadLockFile(scriptLock); err != nil {
				return nil, err
			}
		}
		if err := m.loadDeps(opts, lock, enforceLock); err != nil {
			return nil, err
		}
		m.checkUnusedReplace()
	}
	if opts.StdRoot != "" {
		if err := m.indexTree(opts.StdRoot, "std", true, false, nil); err != nil {
			return nil, err
		}
	}
	if err := m.selectNative(); err != nil {
		return nil, err
	}
	for _, native := range m.nativeModules {
		if err := m.addHeaders(native.dir, native.manifest); err != nil {
			return nil, err
		}
	}
	if m.deferred {
		// KIGUMI_PKG_UNITS=off asks for every body to be checked; a settled
		// replay would defeat it and keep a stale clean result alive.
		if !opts.NoSettled {
			m.trySettle()
		}
		if m.settled == nil {
			m.ensureParsed()
		}
	} else if err := m.parseReachable(); err != nil {
		return nil, err
	} else {
		m.setOrder()
	}
	m.saveMemo()
	if m.loadErr != nil {
		return nil, m.loadErr
	}
	if m.fileOrder != nil {
		m.fileOrder(m.Order)
	}
	return m, nil
}
