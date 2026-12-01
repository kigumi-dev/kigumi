package main

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

func download(url string) []byte {
	resp := must(http.Get(url))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		panic(url + ": " + resp.Status)
	}
	return must(io.ReadAll(resp.Body))
}

func unzipMember(archive []byte, member string) []byte {
	r := must(zip.NewReader(bytes.NewReader(archive), int64(len(archive))))
	for _, f := range r.File {
		if f.Name == member {
			rc := must(f.Open())
			defer rc.Close()
			return must(io.ReadAll(rc))
		}
	}
	panic("no " + member + " in the archive")
}

// fetchInputs downloads every pinned input into dir; read checks the hashes.
func fetchInputs(dir string) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		panic(err)
	}
	for name, in := range inputs {
		data := download(in.url)
		if in.member != "" {
			data = unzipMember(data, in.member)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			panic(err)
		}
		read(dir, name)
	}
}
