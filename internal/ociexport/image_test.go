package ociexport_test

import (
	"archive/tar"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/szymonrychu/any-skills/internal/ociexport"
)

func files() []ociexport.File {
	return []ociexport.File{
		{Path: "scripts/run.sh", Content: []byte("#!/bin/sh\n"), Executable: true},
		{Path: "SKILL.md", Content: []byte("---\nname: a\n---\ntext\n")},
		{Path: "docs/notes/n.txt", Content: []byte("n")},
	}
}

func digestOf(t *testing.T, fs []ociexport.File) string {
	t.Helper()
	img, err := ociexport.Build(fs)
	if err != nil {
		t.Fatal(err)
	}
	d, err := img.Digest()
	if err != nil {
		t.Fatal(err)
	}
	return d.String()
}

func TestSameContentSameDigest(t *testing.T) {
	a, b := digestOf(t, files()), digestOf(t, files())
	if a != b {
		t.Fatalf("one folder gave %s and %s", a, b)
	}
	changed := files()
	changed[1].Content = []byte("---\nname: a\n---\ntexT\n")
	if c := digestOf(t, changed); c == a {
		t.Fatal("a changed byte kept the digest")
	}
}

func TestLayout(t *testing.T) {
	srv := httptest.NewServer(registry.New())
	t.Cleanup(srv.Close)
	img, err := ociexport.Build(files())
	if err != nil {
		t.Fatal(err)
	}
	host := strings.TrimPrefix(srv.URL, "http://")
	ref, err := ociexport.Push(t.Context(), img, host+"/skills/t/a:v1", nil)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := img.Digest()
	if ref != host+"/skills/t/a@"+want.String() {
		t.Fatalf("ref = %s", ref)
	}
	dig, err := name.NewDigest(ref)
	if err != nil {
		t.Fatal(err)
	}
	got, err := remote.Image(dig)
	if err != nil {
		t.Fatal(err)
	}
	layers, err := got.Layers()
	if err != nil || len(layers) != 1 {
		t.Fatalf("layers = %d (%v)", len(layers), err)
	}
	rc, err := layers[0].Uncompressed()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	modes := map[string]int64{}
	content := map[string]string{}
	for tr := tar.NewReader(rc); ; {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			b, _ := io.ReadAll(tr)
			modes[h.Name], content[h.Name] = h.Mode, string(b)
		}
	}
	if content["SKILL.md"] != "---\nname: a\n---\ntext\n" || content["docs/notes/n.txt"] != "n" {
		t.Errorf("content = %q", content)
	}
	if modes["scripts/run.sh"] != 0o755 || modes["SKILL.md"] != 0o644 {
		t.Errorf("modes = %v", modes)
	}
}

func TestTooLarge(t *testing.T) {
	fs := []ociexport.File{{Path: "SKILL.md", Content: []byte("x")}}
	for i := range 10000 {
		fs = append(fs, ociexport.File{Path: fmt.Sprintf("f%d.txt", i), Content: []byte("x")})
	}
	_, err := ociexport.Build(fs)
	if err == nil || !strings.Contains(err.Error(), "10000") {
		t.Fatalf("err = %v, want one naming the 10000 entry limit", err)
	}
}
