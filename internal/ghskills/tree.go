package ghskills

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// Tree is what an archive holds: its skills, and problems that belong to no
// single skill, such as a SKILL.md that is a symbolic link.
type Tree struct {
	Skills   []Found
	Problems []string
}

// Found is one skill of an archive. Path is its folder in the repository ("."
// for a skill at the root). Folder is the name of that folder ("" at the root)
// and Parent the name of the folder above it ("" when there is none). Markdown
// is the SKILL.md as it is. Files are the other files of the skill, with paths
// relative to it, sorted by path. Problems name the files that were left out.
type Found struct {
	Path, Folder, Parent string
	Markdown             []byte
	Files                []skills.File
	Problems             []string
}

type limits struct {
	compressed, unpacked int64
	entries              int
	kept                 int64
	skills               int
	skillFiles           int
	skillBytes           int64
}

var defaultLimits = limits{
	compressed: 64 << 20,
	unpacked:   256 << 20,
	entries:    50_000,
	kept:       64 << 20,
	skills:     500,
	skillFiles: skills.MaxFiles,
	skillBytes: skills.MaxSkillBytes,
}

const (
	narrow     = "; give a folder to narrow what is kept"
	maxKeepDir = 4096 // longest path prefix looked at for a path over the limit
)

func sizeText(n int64) string {
	if n%(1<<20) == 0 {
		return strconv.FormatInt(n>>20, 10) + " MiB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

func countText(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// limitError is a limit a folder cannot help with; folderError is one it can.
func limitError(msg string) error  { return invalid(msg) }
func folderError(msg string) error { return invalid(msg + narrow) }

// capReader fails with over once more than max bytes were read, and passes no
// byte beyond max on.
type capReader struct {
	r    io.Reader
	n    int64
	max  int64
	over error
	err  error
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.err != nil {
		return 0, c.err
	}
	if room := c.max - c.n + 1; int64(len(p)) > room {
		p = p[:room]
	}
	n, err := c.r.Read(p)
	c.n += int64(n)
	if c.n > c.max {
		c.err = c.over
		return n - int(c.n-c.max), c.err
	}
	return n, err
}

// errRecorder remembers the first read error that is not the end of the data,
// so a broken connection can be told from a broken archive.
type errRecorder struct {
	r   io.Reader
	err error
}

func (e *errRecorder) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil && err != io.EOF && e.err == nil {
		e.err = err
	}
	return n, err
}

// leftOut is a file that cannot be part of a skill.
type leftOut struct{ dir, shown, reason string }

type keptFile struct {
	data []byte
	exec bool
}

type collector struct {
	lim    limits
	sha    string
	folder string
	only   map[string]bool

	matched  bool
	count    int
	kept     int64
	skillSet map[string]*[]byte // skill folder -> its SKILL.md, nil when not wanted
	files    map[string]keptFile
	left     []leftOut
	problems []string
}

// readArchive reads a tar.gz stream and groups it. Every limit is enforced
// while reading; nothing is written anywhere.
func readArchive(body io.Reader, sha, folder string, only []string, lim limits) (Tree, error) {
	rec := &errRecorder{r: body}
	comp := &capReader{r: rec, max: lim.compressed, over: limitError("the archive is over " + sizeText(lim.compressed) + " compressed")}
	var unp *capReader
	fail := func(err error) error {
		var ge *Error
		switch {
		case comp.err != nil:
			return comp.err
		case unp != nil && unp.err != nil:
			return unp.err
		case errors.As(err, &ge):
			return ge
		case rec.err != nil:
			return rec.err
		}
		return cutInvalid("the archive could not be read: it is not a valid tar.gz")
	}
	zr, err := gzip.NewReader(comp)
	if err != nil {
		return Tree{}, fail(err)
	}
	defer func() { _ = zr.Close() }()
	unp = &capReader{r: zr, max: lim.unpacked, over: limitError("the archive is over " + sizeText(lim.unpacked) + " unpacked")}
	tr := tar.NewReader(unp)
	c := &collector{lim: lim, sha: sha, folder: folder, skillSet: map[string]*[]byte{}, files: map[string]keptFile{}}
	if len(only) > 0 {
		c.only = map[string]bool{}
		for _, p := range only {
			c.only[p] = true
		}
	}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Tree{}, fail(err)
		}
		if err := c.entry(hdr, tr); err != nil {
			return Tree{}, fail(err)
		}
	}
	if !c.matched {
		return Tree{}, &Error{Msg: c.mismatchText(), Kind: skills.ErrInvalid, cut: true}
	}
	return c.tree(), nil
}

func (c *collector) mismatch() error {
	return invalid(c.mismatchText())
}

func (c *collector) mismatchText() string {
	return "the downloaded archive is not the one of commit " + c.sha
}

func (c *collector) inFolder(p string) bool {
	return c.folder == "" || p == c.folder || strings.HasPrefix(p, c.folder+"/")
}

// wantFiles reports whether files at p can belong to a skill that is asked for.
func (c *collector) wantFiles(p string) bool {
	if c.only == nil {
		return true
	}
	for d := path.Dir(p); ; d = path.Dir(d) {
		if c.only[d] {
			return true
		}
		if d == "." {
			return false
		}
	}
}

func (c *collector) entry(hdr *tar.Header, r io.Reader) error {
	c.count++
	if c.count > c.lim.entries {
		return limitError("the archive has more than " + countText(c.lim.entries) + " entries")
	}
	if hdr.Typeflag == tar.TypeXGlobalHeader {
		if hdr.PAXRecords["comment"] != c.sha {
			return c.mismatch()
		}
		c.matched = true
		return nil
	}
	if !c.matched {
		return c.mismatch()
	}
	if hdr.Typeflag == tar.TypeDir {
		return nil
	}
	first, rest, ok := strings.Cut(hdr.Name, "/")
	switch {
	case !ok || rest == "":
		return nil // not inside the archive folder
	case first == "" || first == "..":
		c.unsafe(hdr.Name)
		return nil
	case len(rest) > skills.MaxPath:
		cut := rest
		if len(cut) > maxKeepDir {
			cut = cut[:maxKeepDir]
		}
		dir := "."
		if i := strings.LastIndexByte(cut, '/'); i >= 0 {
			dir = cut[:i]
		}
		if c.inFolder(dir) {
			if strings.HasSuffix(rest, "/SKILL.md") {
				c.problems = append(c.problems, show(rest)+": path longer than 512 bytes, so it is not a skill")
			} else {
				c.left = append(c.left, leftOut{dir: dir, shown: rest, reason: "path longer than 512 bytes"})
			}
		}
		return nil
	case !repoPathOK(rest):
		c.unsafe(rest)
		return nil
	case !c.inFolder(rest):
		return nil
	}
	base, dir := path.Base(rest), path.Dir(rest)
	switch hdr.Typeflag {
	case tar.TypeSymlink, tar.TypeLink:
		kind := "symbolic link"
		if hdr.Typeflag == tar.TypeLink {
			kind = "hard link"
		}
		if base == "SKILL.md" {
			c.problems = append(c.problems, fmt.Sprintf("%s is a %s, so %s is not a skill", show(rest), kind, show(dirText(dir))))
			return nil
		}
		c.left = append(c.left, leftOut{dir: dir, shown: rest, reason: kind})
		return nil
	case tar.TypeReg:
	default:
		c.left = append(c.left, leftOut{dir: dir, shown: rest, reason: "not a regular file"})
		return nil
	}
	if base == "SKILL.md" {
		return c.skillMD(dir, rest, hdr, r)
	}
	if !c.wantFiles(rest) {
		return nil
	}
	if _, dup := c.files[rest]; dup {
		c.problems = append(c.problems, show(rest)+" appears twice in the archive; the first is used")
		return nil
	}
	data, err := c.read(hdr, r)
	if err != nil {
		return err
	}
	c.files[rest] = keptFile{data: data, exec: hdr.Mode&0o111 != 0}
	return nil
}

func (c *collector) skillMD(dir, rest string, hdr *tar.Header, r io.Reader) error {
	if _, dup := c.skillSet[dir]; dup {
		c.problems = append(c.problems, show(rest)+" appears twice in the archive; the first is used")
		return nil
	}
	if len(c.skillSet) >= c.lim.skills {
		return folderError("the repository has more than " + countText(c.lim.skills) + " skills")
	}
	if c.only != nil && !c.only[dir] {
		c.skillSet[dir] = nil
		return nil
	}
	data, err := c.read(hdr, r)
	if err != nil {
		return err
	}
	c.skillSet[dir] = &data
	return nil
}

func (c *collector) read(hdr *tar.Header, r io.Reader) ([]byte, error) {
	if hdr.Size < 0 || hdr.Size > c.lim.kept-c.kept {
		return nil, folderError("the files to keep are over " + sizeText(c.lim.kept))
	}
	data := make([]byte, hdr.Size)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	c.kept += hdr.Size
	return data, nil
}

func (c *collector) unsafe(name string) {
	if c.folder == "" || strings.Contains(name, c.folder+"/") {
		c.problems = append(c.problems, show(name)+": unsafe path, left out")
	}
}

// owner finds the nearest skill folder at or above dir.
func (c *collector) owner(dir string) (string, bool) {
	for {
		if _, ok := c.skillSet[dir]; ok {
			return dir, true
		}
		if dir == "." {
			return "", false
		}
		dir = path.Dir(dir)
	}
}

func (c *collector) tree() Tree {
	byDir := map[string]*Found{}
	var dirs []string
	for dir, md := range c.skillSet {
		if md == nil {
			continue
		}
		parent, folder := "", ""
		if dir != "." {
			folder = path.Base(dir)
			if up := path.Dir(dir); up != "." {
				parent = path.Base(up)
			}
		}
		byDir[dir] = &Found{Path: dir, Folder: folder, Parent: parent, Markdown: *md}
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	owned := map[string][]string{}
	for p := range c.files {
		if d, ok := c.owner(path.Dir(p)); ok && byDir[d] != nil {
			owned[d] = append(owned[d], p)
		}
	}
	for _, l := range c.left {
		if d, ok := c.owner(l.dir); ok && byDir[d] != nil {
			byDir[d].Problems = append(byDir[d].Problems, show(relTo(d, l.shown))+": "+l.reason+", left out")
		}
	}
	var out Tree
	for _, d := range dirs {
		f := byDir[d]
		paths := owned[d]
		sort.Strings(paths)
		var total int64
		for _, p := range paths {
			rel := relTo(d, p)
			kf := c.files[p]
			switch {
			case !skills.ValidFilePath(rel):
				f.Problems = append(f.Problems, show(rel)+": reserved or unsafe path, left out")
			case len(f.Files) >= c.lim.skillFiles:
				f.Problems = append(f.Problems, show(rel)+": more than "+strconv.Itoa(c.lim.skillFiles)+" files in a skill, left out")
			case total+int64(len(kf.data)) > c.lim.skillBytes:
				f.Problems = append(f.Problems, show(rel)+": more than "+sizeText(c.lim.skillBytes)+" of files in a skill, left out")
			default:
				total += int64(len(kf.data))
				sum := sha256.Sum256(kf.data)
				f.Files = append(f.Files, skills.File{
					FileInfo: skills.FileInfo{Path: rel, Size: int64(len(kf.data)), SHA256: hex.EncodeToString(sum[:]), Executable: kf.exec},
					Content:  kf.data,
				})
			}
		}
		sort.Strings(f.Problems)
		out.Skills = append(out.Skills, *f)
	}
	out.Problems = append(out.Problems, c.problems...)
	sort.Strings(out.Problems)
	return out
}

func relTo(dir, p string) string {
	if dir == "." {
		return p
	}
	return strings.TrimPrefix(p, dir+"/")
}

func dirText(dir string) string {
	if dir == "." {
		return "the repository root"
	}
	return dir
}

// show makes a path printable and short for a message.
func show(p string) string {
	if len(p) > 100 {
		return strconv.QuoteToASCII(p[:100]) + "..."
	}
	if repoPathOK(p) {
		return p
	}
	return strconv.QuoteToASCII(p)
}
