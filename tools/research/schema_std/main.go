package main

import (
	"flag"
	"fmt"
	"os"

	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/contract/schema"
	"kigumi/internal/toolchain/driver"
)

type stdScope struct {
	pkgs []schema.OwnPackage
}

func (s stdScope) OwnPackages() []schema.OwnPackage { return s.pkgs }

func main() {
	std := flag.String("std", "", "std directory")
	offline := flag.Bool("offline", true, "never fetch toolchains or dependencies")
	outPath := flag.String("out", "-", "output schema JSON path")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: schema_std [flags] <module-root|entry.kg>")
		os.Exit(2)
	}
	s := session.Session{Std: *std, Offline: *offline}
	m, err := s.Load(flag.Arg(0), false, os.Stderr)
	if err != nil {
		fail(err)
	}
	m.EveryBody()
	res, err := driver.Check(m)
	if err != nil {
		fail(err)
	}
	var pkgs []schema.OwnPackage
	for _, path := range m.Order {
		pkg := m.Packages[path]
		if pkg.Std {
			pkgs = append(pkgs, schema.OwnPackage{Path: path, Files: pkg.Files})
		}
	}
	tgt, err := s.Target()
	if err != nil {
		fail(err)
	}
	mod, _ := schema.Build(stdScope{pkgs: pkgs}, res, schema.Options{Target: tgt.Name(), Profile: tgt.Profile})
	data, err := schema.ProjectDocumentJSON(mod)
	if err != nil {
		fail(err)
	}
	if len(data) == 0 || data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	if *outPath == "-" {
		_, err = os.Stdout.Write(data)
		if err != nil {
			fail(err)
		}
		return
	}
	if err := os.WriteFile(*outPath, data, 0o644); err != nil {
		fail(err)
	}
	fmt.Fprintf(os.Stderr, "schema_std: %d declarations, %d bytes\n", len(mod.Declarations), len(data))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "schema_std:", err)
	os.Exit(1)
}
