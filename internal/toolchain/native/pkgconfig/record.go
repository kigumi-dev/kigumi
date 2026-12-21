// Package pkgconfig records explicit discovery results for native builds.
package pkgconfig

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const SchemaVersion = 1

type Input struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
}

type Package struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Input
}

type Record struct {
	SchemaVersion int               `json:"schemaVersion"`
	Names         []string          `json:"names"`
	Static        bool              `json:"static,omitempty"`
	Tool          Input             `json:"tool"`
	ToolVersion   string            `json:"toolVersion"`
	Environment   map[string]string `json:"environment,omitempty"`
	Packages      []Package         `json:"packages"`
	CFlags        []string          `json:"cflags"`
	LDFlags       []string          `json:"ldflags"`
}

func Digest(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func Read(path string) (Record, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Record{}, err
	}
	return Decode(data)
}

func Decode(data []byte) (Record, error) {
	var r Record
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return r, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return r, fmt.Errorf("native config must contain one JSON object")
	}
	if r.SchemaVersion != SchemaVersion {
		return r, fmt.Errorf("unsupported native config schemaVersion %d; regenerate with kigumi mod pkg-config --replace --output <file> <packages>", r.SchemaVersion)
	}
	if len(r.Names) == 0 || len(r.Packages) == 0 {
		return r, fmt.Errorf("native config needs names and recorded packages; regenerate with kigumi mod pkg-config")
	}
	if !validInput(r.Tool) || strings.TrimSpace(r.ToolVersion) == "" {
		return r, fmt.Errorf("native config needs a recorded pkg-config tool path, digest and version")
	}
	for name := range r.Environment {
		allowed := false
		for _, candidate := range environmentNames {
			allowed = allowed || name == candidate
		}
		if !allowed {
			return r, fmt.Errorf("unsupported recorded pkg-config environment variable %q", name)
		}
	}
	seen := map[string]bool{}
	for _, p := range r.Packages {
		if !validName(p.Name) || p.Version == "" || !validInput(p.Input) || seen[p.Name] {
			return r, fmt.Errorf("invalid recorded pkg-config package %q", p.Name)
		}
		seen[p.Name] = true
	}
	for _, name := range r.Names {
		if !seen[name] {
			return r, fmt.Errorf("native config has no recorded package %q", name)
		}
	}
	if _, err := Flags(r.CFlags, false); err != nil {
		return r, err
	}
	if _, err := Flags(r.LDFlags, true); err != nil {
		return r, err
	}
	return r, nil
}

func (r Record) Verify() error {
	for _, p := range r.Packages {
		digest, err := Digest(p.Path)
		if err != nil || digest != p.Digest {
			return fmt.Errorf("recorded pkg-config input %q changed or is missing; rerun kigumi mod pkg-config --output <file> %s", p.Path, strings.Join(r.Names, " "))
		}
	}
	return nil
}

func validInput(input Input) bool {
	if !filepath.IsAbs(input.Path) || strings.ContainsRune(input.Path, 0) || len(input.Digest) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(input.Digest)
	return err == nil
}
