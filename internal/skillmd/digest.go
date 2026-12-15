package skillmd

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
)

// FileRef is a supporting file of a skill as the digest sees it.
type FileRef struct {
	Path, SHA256 string
	Executable   bool
}

// Digest identifies the content: the text and the files, in any order. The name
// in the header does not count, so a renamed skill keeps its digest.
func (d Doc) Digest(files []FileRef) string {
	if h, err := ReadHeader(d.Header); err == nil && h.HasName {
		d.Header = h.name.put(h.Raw, "x")
	}
	md := d.Compile()
	b := fmt.Appendf(nil, "%d\n%s", len(md), md)
	for _, f := range slices.SortedFunc(slices.Values(files), func(a, b FileRef) int { return cmp.Compare(a.Path, b.Path) }) {
		b = fmt.Appendf(b, "%q %s %t\n", f.Path, f.SHA256, f.Executable)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
