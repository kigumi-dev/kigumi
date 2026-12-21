package sem

import "kigumi/internal/compiler/syntax"

// collectEntry classifies top-level statements: the entry file's
// statements form the implicit main; anywhere else they are errors.
func (r *Result) collectEntry(pkg PackageID) {
	p := &r.Packages[pkg]
	for _, f := range p.Files {
		t := r.tree(f)
		switch {
		case f == p.Entry:
			r.entryScope(f)
		case r.isTestFile(f):
			r.streamScope(f, ScopeTest)
		case r.isBuildProgramFile(f):
			r.streamScope(f, ScopeBuild)
		}
		var stmts []syntax.NodeID
		for _, d := range r.topDecls(f) {
			if isStatementKind(t.Kind(d)) {
				stmts = append(stmts, d)
			}
		}
		if f != p.Entry {
			for _, s := range stmts {
				r.errAt(f, s, cEntryStmtOutsideEntry)
			}
			continue
		}
		if len(stmts) == 0 {
			continue
		}
		p.HasScript = true
		id := r.newEntity(Entity{Kind: EntImplicitMain, Name: "main", Pkg: pkg, File: f, Node: t.Root, Tok: 0})
		r.Entities[id].Detail = r.addFn(FnInfo{Body: t.Root})
		r.implicitMain[pkg] = id
		if b, ok := r.Scopes[p.Scope].Names["main"]; ok && b.Set != 0 {
			for _, m := range r.Overloads[b.Set].Members {
				r.errAt(r.Entities[m].File, r.Entities[m].Node, cMainImplicitExplicit)
			}
		}
	}
}

// entryScope adds the entry-only names host, print and eprint under the
// file scope of an entry file. Freestanding targets have no
// host capabilities; print still reaches the embedder's rt_sys_write.
func (r *Result) entryScope(f FileID) {
	scope := r.newScope(ScopeEntry, r.fileScopes[f], f, r.tree(f).Root)
	r.fileScopes[f] = scope
	r.Files[f].Scopes[r.tree(f).Root] = scope
	for _, name := range r.entryOnlyNames() {
		id := r.newEntity(Entity{Kind: EntIntrinsic, Name: name, File: f, Flags: EfEntryOnly, Vis: Visibility{Level: VisPub}})
		r.define(scope, name, Binding{Ent: id})
	}
}

// streamScope adds the output intrinsics under a test or build file's scope.
// A test or build scope never binds host.
func (r *Result) streamScope(f FileID, kind ScopeKind) {
	scope := r.newScope(kind, r.fileScopes[f], f, r.tree(f).Root)
	r.fileScopes[f] = scope
	r.Files[f].Scopes[r.tree(f).Root] = scope
	r.bindStreamNames(scope, f)
}

// testBodyScope is the per-test-block output scope, distinct from an entry or
// file scope so it never leaks to ordinary helpers in the same file.
func (r *Result) testBodyScope(f FileID, node syntax.NodeID) ScopeID {
	scope := r.newScope(ScopeTest, r.fileScopes[f], f, node)
	r.bindStreamNames(scope, f)
	return scope
}

func (r *Result) bindStreamNames(scope ScopeID, f FileID) {
	for _, name := range r.streamOnlyNames() {
		id := r.newEntity(Entity{Kind: EntIntrinsic, Name: name, File: f, Flags: EfEntryOnly, Vis: Visibility{Level: VisPub}})
		r.define(scope, name, Binding{Ent: id})
	}
}

func (r *Result) isTestFile(f FileID) bool { return r.testFiles[r.tree(f)] }

func (r *Result) isBuildProgramFile(f FileID) bool {
	bp := r.mod.BuildProgram
	return bp != "" && r.Packages[r.packageOf(f)].Path == bp
}

// isBuildProgramPackage reports whether pkg is the checked build.kg package.
func (r *Result) isBuildProgramPackage(pkg PackageID) bool {
	bp := r.mod.BuildProgram
	return bp != "" && r.Packages[pkg].Path == bp
}

// hasTestScope reports whether pkg binds print/eprint somewhere: a loaded
// `_test.kg` file or a test block body.
func (r *Result) hasTestScope(pkg PackageID) bool {
	for _, f := range r.Packages[pkg].Files {
		if r.isTestFile(f) {
			return true
		}
		t := r.tree(f)
		for _, d := range r.topDecls(f) {
			if t.Kind(d) == syntax.TestDecl {
				return true
			}
		}
	}
	return false
}

// streamScopeConflict reports whether name is a print/eprint intrinsic that a
// package-level declaration would shadow in a test or build scope.
func (r *Result) streamScopeConflict(pkg PackageID, name string) bool {
	if name != "print" && name != "eprint" {
		return false
	}
	return r.isBuildProgramPackage(pkg) || r.hasTestScope(pkg)
}

// streamOnlyNames lists the output intrinsics test and build scopes bind.
func (r *Result) streamOnlyNames() []string { return []string{"print", "eprint"} }

// entryOnlyNames lists the names entryScope binds in an entry file; checkTopName
// uses the same list to reject a top-level declaration of one of them before
// entryScope runs and silently shadows it.
func (r *Result) entryOnlyNames() []string {
	names := []string{"host", "print", "eprint"}
	if r.target == Freestanding {
		names = names[1:]
	}
	return names
}
