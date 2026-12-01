package driver_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const teeCorpusRoot = "../../../testdata/conformance"

type teeManifest struct {
	Schema  int        `json:"schema"`
	Comment string     `json:"comment"`
	Suites  []teeSuite `json:"suites"`
}

type teeSuite struct {
	Primitive string            `json:"primitive"`
	Source    string            `json:"source"`
	Path      string            `json:"path"`
	Blobs     map[string]string `json:"-"`
	Vectors   []teeVector       `json:"vectors"`
}

type teeVectorFile struct {
	Primitive string            `json:"primitive"`
	Source    string            `json:"source"`
	Blobs     map[string]string `json:"blobs"`
	Vectors   []teeVector       `json:"vectors"`
}

type teeVector struct {
	ID              string         `json:"id"`
	Op              string         `json:"op"`
	Hex             string         `json:"hex"`
	Hex2            string         `json:"hex2"`
	Hex3            string         `json:"hex3"`
	MrTd            string         `json:"mrTd"`
	Log             string         `json:"log"`
	Rtmrs           []string       `json:"rtmrs"`
	IdKeyDigest     string         `json:"idKeyDigest"`
	AuthorKeyDigest string         `json:"authorKeyDigest"`
	Debug           bool           `json:"debug"`
	Nonce           string         `json:"nonce"`
	Rim             string         `json:"rim"`
	Rems            []string       `json:"rems"`
	ReportKey       string         `json:"reportKey"`
	Measurement     string         `json:"measurement"`
	Options         []string       `json:"options"`
	Quote           string         `json:"quote"`
	Anchors         string         `json:"anchors"`
	Now             int64          `json:"now"`
	MinTcb          uint64         `json:"minTcb"`
	Report2         string         `json:"report2"`
	ReportData      string         `json:"reportData"`
	Collateral      *teeCollateral `json:"collateral"`
	Accept          string         `json:"accept"`
	MinEvaluation   uint32         `json:"minEvaluation"`
	Expected        string         `json:"expected"`
}

// teeCollateral names the blobs that make up one DCAP collateral set.
type teeCollateral struct {
	TcbInfo    string `json:"tcbInfo"`
	TcbChain   string `json:"tcbChain"`
	QeIdentity string `json:"qeIdentity"`
	QeChain    string `json:"qeChain"`
	PckCrl     string `json:"pckCrl"`
	RootCrl    string `json:"rootCrl"`
}

func (v *teeVector) blobRefs() []string {
	var refs []string
	if v.Quote != "" {
		refs = append(refs, v.Quote)
	}
	if c := v.Collateral; c != nil {
		refs = append(refs, c.TcbInfo, c.TcbChain, c.QeIdentity, c.QeChain, c.PckCrl, c.RootCrl)
	}
	return refs
}

func loadTeeCorpus(t *testing.T, p *teePlatform) *teeManifest {
	t.Helper()
	base, err := filepath.Abs(filepath.Join(teeCorpusRoot, p.dir))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(base, "manifest.json"))
	if err != nil {
		t.Fatalf("read %s manifest: %v", p.dir, err)
	}
	var m teeManifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("parse %s manifest: %v", p.dir, err)
	}
	if m.Schema != 1 || len(m.Suites) == 0 {
		t.Fatalf("%s manifest schema = %d, suites = %d", p.dir, m.Schema, len(m.Suites))
	}
	seenPrimitive := map[string]bool{}
	seenVector := map[string]string{}
	usedFiles := map[string]bool{"manifest.json": true}
	for i := range m.Suites {
		suite := &m.Suites[i]
		if suite.Primitive == "" || seenPrimitive[suite.Primitive] {
			t.Fatalf("%s suite %d: empty or duplicate primitive %q", p.dir, i, suite.Primitive)
		}
		seenPrimitive[suite.Primitive] = true
		clean := filepath.Clean(suite.Path)
		if clean != suite.Path || suite.Path == "" || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			t.Fatalf("%s: vector path %q must be a relative file inside testdata/conformance/%s", suite.Primitive, suite.Path, p.dir)
		}
		usedFiles[clean] = true
		raw, err := os.ReadFile(filepath.Join(base, clean))
		if err != nil {
			t.Fatalf("%s: read vector file: %v", suite.Primitive, err)
		}
		var f teeVectorFile
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&f); err != nil {
			t.Fatalf("%s: parse vector file %s: %v", suite.Primitive, suite.Path, err)
		}
		if f.Primitive != suite.Primitive {
			t.Fatalf("%s: vector file declares primitive %q", suite.Primitive, f.Primitive)
		}
		if f.Source == "" {
			t.Fatalf("%s: no source is recorded", suite.Primitive)
		}
		if len(f.Vectors) == 0 {
			t.Fatalf("%s: vector file has no vectors", suite.Primitive)
		}
		for j := range f.Vectors {
			v := &f.Vectors[j]
			if v.ID == "" || v.Expected == "" {
				t.Fatalf("%s: vector %d needs an id and expected value", suite.Primitive, j)
			}
			key := suite.Primitive + "/" + v.ID
			if other, ok := seenVector[key]; ok {
				t.Fatalf("vector id %q is used by both %s and %s", key, other, suite.Primitive)
			}
			seenVector[key] = suite.Primitive
			if err := p.validate(v); err != nil {
				t.Fatalf("%s/%s: %v", suite.Primitive, v.ID, err)
			}
			for _, ref := range v.blobRefs() {
				if _, ok := f.Blobs[ref]; !ok {
					t.Fatalf("%s/%s: references missing blob %q", suite.Primitive, v.ID, ref)
				}
			}
		}
		suite.Vectors = f.Vectors
		suite.Blobs = f.Blobs
		if suite.Source == "" {
			suite.Source = f.Source
		}
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatalf("read %s corpus directory: %v", p.dir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || usedFiles[entry.Name()] {
			continue
		}
		t.Errorf("testdata/conformance/%s/%s is not referenced by manifest.json", p.dir, entry.Name())
	}
	return &m
}

func parseTeeResults(t *testing.T, out string) map[string]string {
	t.Helper()
	results := map[string]string{}
	if out == "" {
		return results
	}
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		id, value, ok := strings.Cut(line, "\t")
		if !ok || id == "" {
			t.Fatalf("conformance program emitted a malformed line %q", line)
		}
		if _, dup := results[id]; dup {
			t.Fatalf("conformance program emitted %q twice", id)
		}
		results[id] = value
	}
	return results
}
