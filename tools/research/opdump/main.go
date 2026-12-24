package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"kigumi/internal/cli/session"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/driver"
)

var allFacts = []sem.OpFact{
	sem.FactAlloc, sem.FactRelease, sem.FactBlock, sem.FactSuspend,
	sem.FactPanic, sem.FactIO, sem.FactSync, sem.FactSpawn,
}

func main() {
	std := flag.String("std", "", "std directory")
	offline := flag.Bool("offline", true, "never fetch toolchains or dependencies")
	target := flag.String("target", "", "target triple")
	sys := flag.String("sys", "", "runtime system layer")
	profile := flag.String("profile", "", "allocation-failure profile")
	allocator := flag.String("allocator", "", "allocator profile")
	blocking := flag.String("blocking-executor", "", "async/blocking execution-agent profile")
	outPath := flag.String("out", "-", "output JSON path for the summary map")
	causesPath := flag.String("causes-out", "", "optional output JSON path for unknown-fact cause labels")
	bodilessPath := flag.String("bodiless-out", "", "optional output JSON path for bodiless public fn metadata")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: opdump [flags] <module-root|entry.kg>")
		os.Exit(2)
	}
	targetPath := flag.Arg(0)

	s := session.Session{
		Std: *std, Offline: *offline, Triple: *target, Sys: *sys,
		Profile: *profile, Allocator: *allocator, BlockingExecutor: *blocking,
	}
	m, err := s.Load(targetPath, false, os.Stderr)
	if err != nil {
		fail(err)
	}
	m.EveryBody()
	res, err := driver.Check(m)
	if err != nil {
		fail(err)
	}

	summaries := map[string]sem.OpSummaryJSON{}
	causes := map[string]map[string]string{}
	bodiless := map[string]bodilessEntry{}
	for id := 1; id < len(res.Entities); id++ {
		e := &res.Entities[id]
		if e.Kind != sem.EntFn || e.Vis.Level != sem.VisPub || e.Flags&sem.EfPoison != 0 {
			continue
		}
		key := entityKey(res, sem.EntityID(id))
		for n := 2; ; n++ {
			if _, dup := summaries[key]; !dup {
				break
			}
			key = key + "#" + string(rune('0'+n))
		}
		summary := res.OpSummaryOf(sem.EntityID(id))
		summaries[key] = summary
		info := res.Fn(sem.EntityID(id))
		if *bodilessPath != "" && info.Body == 0 {
			pkg := res.Packages[e.Pkg].Path
			owner := ""
			if info.Owner != 0 {
				owner = res.Entities[info.Owner].Name
			}
			bodiless[key] = bodilessEntry{
				Pkg: pkg, Owner: owner, Name: e.Name,
				Pure:     info.Declared&sem.EffPure != 0,
				Blocking: info.Blocking || knownBlockFact(summary),
				Summary:  summary,
			}
		}
		if *causesPath == "" {
			continue
		}
		byFact := map[string]string{}
		for _, f := range allFacts {
			name := f.String()
			unknown := false
			for _, fact := range summary.Facts {
				if fact.Fact == name && fact.Unknown {
					unknown = true
					break
				}
			}
			if !unknown {
				continue
			}
			byFact[name] = unknownCause(res, sem.EntityID(id), f)
		}
		if len(byFact) > 0 {
			causes[key] = byFact
		}
	}
	if err := writeJSON(*outPath, summaries); err != nil {
		fail(err)
	}
	if *causesPath != "" {
		if err := writeJSON(*causesPath, causes); err != nil {
			fail(err)
		}
	}
	if *bodilessPath != "" {
		if err := writeJSON(*bodilessPath, bodiless); err != nil {
			fail(err)
		}
	}
	if res.HasErrors() {
		fmt.Fprintf(os.Stderr, "opdump: %s has semantic errors; summaries still written\n", targetPath)
	}
}

type bodilessEntry struct {
	Pkg      string            `json:"pkg"`
	Owner    string            `json:"owner,omitempty"`
	Name     string            `json:"name"`
	Pure     bool              `json:"pure"`
	Blocking bool              `json:"blocking"`
	Summary  sem.OpSummaryJSON `json:"summary"`
}

func knownBlockFact(summary sem.OpSummaryJSON) bool {
	for _, f := range summary.Facts {
		if f.Fact == sem.FactBlock.String() && !f.Unknown {
			return true
		}
	}
	return false
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "opdump:", err)
	os.Exit(1)
}

func writeJSON(path string, v any) error {
	var w io.Writer = os.Stdout
	if path != "-" {
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func entityKey(res *sem.Result, id sem.EntityID) string {
	e := &res.Entities[id]
	key := res.Packages[e.Pkg].Path + "."
	if info := res.Fn(id); info != nil && info.Owner != 0 {
		key += res.Entities[info.Owner].Name + "."
	}
	return key + e.Name
}

func unknownCause(res *sem.Result, id sem.EntityID, f sem.OpFact) string {
	info := res.Fn(id)
	if info != nil && info.Ops.Facts[f].Maybe && info.Ops.Facts[f].Cause.Unknown {
		cause := info.Ops.Facts[f].Cause
		e := cause.Edge
		if e.Target != 0 {
			t := sem.EntityID(e.Target)
			if res.Entities[t].Kind == sem.EntFn {
				return entityKey(res, t)
			}
			return res.Entities[t].Name
		}
		switch e.Kind {
		case sem.EdgeDrop:
			return "drop `" + res.TypeString(e.Type) + "`"
		case sem.EdgeAsm:
			return "asm block"
		case sem.EdgeCallback:
			return "dynamic callback"
		case sem.EdgeParamCall, sem.EdgeWitnessCall:
			return "deferred param call"
		}
		return "unknown edge"
	}
	if info != nil && info.Body == 0 {
		return "bodiless untrusted fn"
	}
	if info != nil && info.Ops.Untrusted {
		return "untrusted callee summary"
	}
	return "unknown"
}
