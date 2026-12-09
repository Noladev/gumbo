package main

import (
	"bytes"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSourceIsFormatted fails on any Go file gofmt would change, so `go test ./...` (a check
// every dispatch locks) catches what CI's format step catches, on every platform. Line endings
// are normalised first, since a Windows checkout may turn LF into CRLF.
func TestSourceIsFormatted(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata" || d.Name() == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
		out, err := format.Source(src)
		if err != nil {
			t.Errorf("%s: %v", filepath.ToSlash(path), err)
		} else if !bytes.Equal(out, src) {
			t.Errorf("%s isn't gofmt-formatted; run gofmt -w on it", filepath.ToSlash(path))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
