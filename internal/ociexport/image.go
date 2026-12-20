// Package ociexport turns the files of a published skill version into a
// one-layer OCI image in a registry.
package ociexport

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/google/go-containerregistry/pkg/v1/types"
	"github.com/szymonrychu/any-skills/internal/skills"
)

const (
	// MaxEntries is the most entries (files and folders) an image may hold: a
	// consumer of the image fails to start above it.
	MaxEntries = 10000
	// MaxBytes is the most uncompressed content an image may hold.
	MaxBytes = 100 << 20
)

// File is one file of a skill version, SKILL.md included, at its path.
type File struct {
	Path       string
	Content    []byte
	Executable bool
}

// Build returns an image with one gzip layer that holds files at their paths.
// The same files always give the same digest. It refuses an unsafe path, a path
// given twice, and more than MaxEntries entries or MaxBytes of content.
func Build(files []File) (v1.Image, error) {
	files = slices.SortedFunc(slices.Values(files), func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	var size int64
	dirs := map[string]bool{}
	for i, f := range files {
		if !skills.ExportPathOK(f.Path) {
			return nil, fmt.Errorf("file path %q is not allowed in an image", f.Path)
		}
		if i > 0 && files[i-1].Path == f.Path {
			return nil, fmt.Errorf("file %q is given twice", f.Path)
		}
		size += int64(len(f.Content))
		for d := path.Dir(f.Path); d != "."; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	if n := len(files) + len(dirs); n > MaxEntries {
		return nil, fmt.Errorf("%d entries is over the limit of %d entries", n, MaxEntries)
	}
	if size > MaxBytes {
		return nil, fmt.Errorf("%d bytes is over the limit of %d bytes", size, int64(MaxBytes))
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	epoch := time.Unix(0, 0)
	entries := slices.Sorted(func(yield func(string) bool) {
		for d := range dirs {
			if !yield(d + "/") {
				return
			}
		}
		for _, f := range files {
			if !yield(f.Path) {
				return
			}
		}
	})
	byPath := map[string]File{}
	for _, f := range files {
		byPath[f.Path] = f
	}
	for _, e := range entries {
		h := &tar.Header{Name: e, Typeflag: tar.TypeDir, Mode: 0o755, ModTime: epoch, Format: tar.FormatPAX}
		var content []byte
		if f, ok := byPath[e]; ok {
			h.Typeflag, h.Mode, h.Size, content = tar.TypeReg, 0o644, int64(len(f.Content)), f.Content
			if f.Executable {
				h.Mode = 0o755
			}
		}
		if err := tw.WriteHeader(h); err != nil {
			return nil, err
		}
		if _, err := tw.Write(content); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	layer, err := tarball.LayerFromOpener(func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(buf.Bytes())), nil },
		tarball.WithMediaType(types.OCILayer))
	if err != nil {
		return nil, err
	}
	img := mutate.MediaType(empty.Image, types.OCIManifestSchema1)
	img = mutate.ConfigMediaType(img, types.OCIConfigJSON)
	return mutate.AppendLayers(img, layer)
}

// Push writes img to ref (a tag reference) and returns the reference by digest,
// <repository>@sha256:<hex>. A nil auth is anonymous.
func Push(ctx context.Context, img v1.Image, ref string, auth authn.Authenticator) (string, error) {
	tag, err := name.ParseReference(ref)
	if err != nil {
		return "", err
	}
	if auth == nil {
		auth = authn.Anonymous
	}
	if err := remote.Write(tag, img, remote.WithContext(ctx), remote.WithAuth(auth)); err != nil {
		return "", err
	}
	d, err := img.Digest()
	if err != nil {
		return "", err
	}
	return tag.Context().Name() + "@" + d.String(), nil
}
