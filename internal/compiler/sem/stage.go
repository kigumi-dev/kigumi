package sem

import "kigumi/internal/lang/token"

// stageMarks are the table sizes when the user pass began; the zero value is the std pass.
type stageMarks struct {
	pkg, file, ent, set int
}

func (r *Result) userPass() bool { return r.lo.ent > 0 }

func (r *Result) loPkg() int  { return max(r.lo.pkg, 1) }
func (r *Result) loFile() int { return max(r.lo.file, 1) }
func (r *Result) loEnt() int  { return max(r.lo.ent, 1) }

// buildStdUnit checks the std packages alone. Lazy std bodies depend on what the user packages name, so they wait for the user pass.
func buildStdUnit(mod *Module) *Result {
	if mod.Sources == nil {
		mod.Sources = &token.SourceStore{}
	}
	std, _ := splitPackages(mod.Packages)
	sm := *mod
	sm.Packages = std
	r := newResult(&sm, std)
	r.lazyStdBodies = mod.LazyBodies != nil
	if !runPhases(r, r.declPhases()) || r.lazyStdBodies {
		return r
	}
	runPhases(r, r.bodyPhases())
	return r
}

// checkUser adds the user packages to a checked std unit and finishes the check.
func checkUser(r *Result, mod *Module) *Result {
	_, user := splitPackages(mod.Packages)
	r.mod = mod
	r.testFiles = mod.TestFiles
	r.parseFailed = mod.ParseFailed
	r.lo = stageMarks{pkg: len(r.Packages), file: len(r.Files), ent: len(r.Entities), set: len(r.Overloads)}
	r.borrowArgs.settled = false
	r.addPackages(user)
	if !runPhases(r, r.declPhases()) || !runPhases(r, r.bodyPhases()) {
		return r
	}
	runPhases(r, r.postPhases())
	return r
}

func splitPackages(pkgs []*Package) (std, user []*Package) {
	for _, p := range pkgs {
		if p.Std {
			std = append(std, p)
		} else {
			user = append(user, p)
		}
	}
	return std, user
}

// bodyStart is the first entity whose body the next checkBodies visits.
func (r *Result) bodyStart() int {
	if r.lazyStdBodies {
		return 1
	}
	return r.loEnt()
}
