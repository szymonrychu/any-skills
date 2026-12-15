package ghskills

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/ghskills/ghskillstest"
	"github.com/szymonrychu/any-skills/internal/skills"
)

const (
	shaA = "0123456789abcdef0123456789abcdef01234567"
	shaB = "fedcba9876543210fedcba9876543210fedcba98"
)

func md(name string) []byte {
	return []byte("---\nname: " + name + "\ndescription: made up " + name + "\n---\n\n# " + name + "\n")
}

// fixture is a made-up repository: nothing in it comes from a real one.
func fixture() []ghskillstest.Entry {
	return []ghskillstest.Entry{
		{Path: "README.md", Content: []byte("readme")},
		{Path: "skills/alpha/SKILL.md", Content: md("alpha")},
		{Path: "skills/alpha/notes.txt", Content: []byte("notes")},
		{Path: "skills/alpha/scripts/run.sh", Content: []byte("#!/bin/sh\n"), Mode: 0o755},
		{Path: "skills/beta/SKILL.md", Content: md("beta")},
		{Path: "tools/gamma/SKILL.md", Content: md("gamma")},
		{Path: "delta/SKILL.md", Content: md("delta")},
	}
}

func newClient(t *testing.T, entries []ghskillstest.Entry) (*Client, *ghskillstest.Fake) {
	t.Helper()
	f := ghskillstest.Server(t, "acme/skillset",
		map[string]string{"v1": shaA, "main": shaA, "feature/x": shaB, "0123456": shaA},
		map[string][]ghskillstest.Entry{shaA: entries, shaB: entries})
	return New(f), f
}

func paths(t Tree) []string {
	var out []string
	for _, s := range t.Skills {
		out = append(out, s.Path)
	}
	return out
}

func TestParseRepo(t *testing.T) {
	good := map[string]string{
		"acme/skillset":                         "acme/skillset",
		"Acme/SkillSet":                         "acme/skillset",
		"https://github.com/acme/skillset":      "acme/skillset",
		"https://github.com/acme/skillset.git":  "acme/skillset",
		"https://github.com/acme/skillset/":     "acme/skillset",
		"https://GitHub.com/acme/skillset.git/": "acme/skillset",
		"a/b.c_d-e":                             "a/b.c_d-e",
	}
	for in, want := range good {
		got, err := ParseRepo(in)
		if err != nil || got != want {
			t.Errorf("ParseRepo(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	long := []string{"https://github.com/acme/skillset/tree/main", "https://github.com/acme/skillset/tree/main/skills", "acme/skillset/extra"}
	for _, in := range long {
		_, err := ParseRepo(in)
		if err == nil || err.Error() != "give the version and the folder in their own fields" || !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("ParseRepo(%q) = %v", in, err)
		}
	}
	bad := []string{"", "acme", "/acme/skillset", "-acme/skillset", "acme-/skillset", "ac--me/skillset", strings.Repeat("a", 40) + "/x",
		"acme/", "acme/.", "acme/..", "acme/sk illset", "acme/skill?x", "acme/skill#x", "http://github.com/acme/skillset",
		"https://gitlab.com/acme/skillset", "https://github.com.evil.com/acme/skillset", "https://user@github.com/acme/skillset",
		"git@github.com:acme/skillset", "acme/skillset\n", "acme\\skillset", "acme/" + strings.Repeat("x", 101), ".git", "acme/.git"}
	for _, in := range bad {
		if got, err := ParseRepo(in); err == nil {
			t.Errorf("ParseRepo(%q) = %q, want an error", in, got)
		}
	}
}

func TestResolve(t *testing.T) {
	c, f := newClient(t, fixture())
	ctx := context.Background()
	for _, tc := range [][2]string{{"v1", shaA}, {"main", shaA}, {"feature/x", shaB}, {"0123456", shaA}} {
		got, err := c.Resolve(ctx, "Acme/SkillSet", tc[0])
		if err != nil || got != tc[1] {
			t.Errorf("Resolve(%q) = %q, %v", tc[0], got, err)
		}
	}
	reqs := f.Requests()
	if len(reqs) != 4 || reqs[0].Host != "api.github.com" || reqs[0].Path != "/repos/acme/skillset/commits/v1" || reqs[2].Path != "/repos/acme/skillset/commits/feature/x" {
		t.Fatalf("requests = %+v", reqs)
	}
	if reqs[0].Header.Get("Accept") != "application/vnd.github.sha" || reqs[0].Header.Get("User-Agent") != "any-skills" {
		t.Errorf("headers = %v", reqs[0].Header)
	}
	before := len(f.Requests())
	got, err := c.Resolve(ctx, "acme/skillset", strings.ToUpper(shaA))
	if err != nil || got != shaA || len(f.Requests()) != before {
		t.Errorf("full sha: %q %v, requests %d -> %d", got, err, before, len(f.Requests()))
	}

	_, err = c.Resolve(ctx, "acme/skillset", "v9")
	if err == nil || err.Error() != `acme/skillset has no tag, branch or commit "v9"` || !errors.Is(err, skills.ErrNotFound) {
		t.Errorf("unknown version: %v", err)
	}
	_, err = c.Resolve(ctx, "acme/nothing", "v1")
	if err == nil || err.Error() != "GitHub has no public repository acme/nothing" || !errors.Is(err, skills.ErrNotFound) {
		t.Errorf("unknown repo: %v", err)
	}
	for _, bad := range []string{"", "v1 x", "a..b", "a//b", "-x", "a/./b", "./a", "v1/", "x?y", strings.Repeat("a", 201)} {
		if _, err := c.Resolve(ctx, "acme/skillset", bad); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("version %q: %v", bad, err)
		}
	}
	if n := len(f.Requests()); n != before+2 {
		t.Errorf("bad versions reached the network: %d requests", n-before-2)
	}

	reset := time.Date(2030, 1, 2, 14, 5, 0, 0, time.UTC)
	cases := []struct {
		name   string
		answer func(w http.ResponseWriter)
		want   string
	}{
		{"rate limit", func(w http.ResponseWriter) {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
			w.WriteHeader(http.StatusForbidden)
		}, "GitHub allows no more requests from this address until 14:05 UTC"},
		{"too many", func(w http.ResponseWriter) {
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
			w.WriteHeader(http.StatusTooManyRequests)
		}, "GitHub allows no more requests from this address until 14:05 UTC"},
		{"bad gateway", func(w http.ResponseWriter) { w.WriteHeader(http.StatusBadGateway) }, "GitHub answered 502; try again later"},
		{"plain 403", func(w http.ResponseWriter) { w.WriteHeader(http.StatusForbidden) }, "GitHub answered 403; try again later"},
		{"nonsense", func(w http.ResponseWriter) { _, _ = io.WriteString(w, "<html>") }, "GitHub answered something unexpected; try again later"},
	}
	for _, tc := range cases {
		f.Override = func(w http.ResponseWriter, r *http.Request) bool { tc.answer(w); return true }
		if _, err := c.Resolve(ctx, "acme/skillset", "v1"); err == nil || err.Error() != tc.want {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}

	c.resolve = 50 * time.Millisecond
	f.Override = func(w http.ResponseWriter, r *http.Request) bool {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
		return true
	}
	if _, err := c.Resolve(ctx, "acme/skillset", "v1"); err == nil || err.Error() != "GitHub did not answer in time; try again" {
		t.Errorf("timeout: %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.Resolve(cctx, "acme/skillset", "v1"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

const refused = "GitHub redirected the request somewhere it may not go; refused"

func TestRedirects(t *testing.T) {
	real := "https://codeload.github.com/acme/skillset/tar.gz/" + shaA
	cases := []struct {
		name  string
		chain []string
		ok    bool
	}{
		{"none", nil, true},
		{"three within the host", []string{"https://codeload.github.com/r1", "https://codeload.github.com/r2", real}, true},
		{"a fourth", []string{"https://codeload.github.com/r1", "https://codeload.github.com/r2", "https://codeload.github.com/r3", real}, false},
		{"other host", []string{"https://evil.example.com/x"}, false},
		{"the other github host", []string{"https://api.github.com/x"}, false},
		{"host with a port", []string{"https://codeload.github.com:8443/x"}, false},
		{"http", []string{"http://codeload.github.com/x"}, false},
		{"other host after one good hop", []string{"https://codeload.github.com/r1", "https://evil.example.com/x"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, f := newClient(t, fixture())
			k := 0
			f.Override = func(w http.ResponseWriter, r *http.Request) bool {
				if k < len(tc.chain) {
					k++
					http.Redirect(w, r, tc.chain[k-1], http.StatusFound)
					return true
				}
				return false
			}
			tree, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil)
			if tc.ok {
				if err != nil || len(tree.Skills) != 4 {
					t.Fatalf("err %v, %d skills", err, len(tree.Skills))
				}
				return
			}
			if err == nil || err.Error() != refused {
				t.Fatalf("err = %v", err)
			}
			for _, r := range f.Requests() {
				if r.Host != "codeload.github.com" {
					t.Errorf("a request went to %s", r.Host)
				}
			}
		})
	}
}

func TestOnlyTheTwoHosts(t *testing.T) {
	c, f := newClient(t, fixture())
	if _, err := c.Resolve(context.Background(), "acme/skillset", "v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil); err != nil {
		t.Fatal(err)
	}
	for _, r := range f.Requests() {
		if r.Host != "api.github.com" && r.Host != "codeload.github.com" {
			t.Errorf("host %s", r.Host)
		}
	}
	// The URLs come from checked parts only; nothing can smuggle a path or host in.
	for _, repo := range []string{"acme/skillset/../../x", "acme/skillset@evil.com", "acme/skill%2fset"} {
		if _, err := c.Fetch(context.Background(), repo, shaA, "", nil); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%q: %v", repo, err)
		}
	}
	for _, sha := range []string{"v1", shaA[:39], shaA + "0", strings.Repeat("g", 40), "../" + shaA[3:]} {
		if _, err := c.Fetch(context.Background(), "acme/skillset", sha, "", nil); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("sha %q: %v", sha, err)
		}
	}
	for _, folder := range []string{"/x", "x/../y", "x//y", "x\\y", "..", ".", strings.Repeat("x", 513), "x\x00"} {
		if _, err := c.Fetch(context.Background(), "acme/skillset", shaA, folder, nil); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("folder %q: %v", folder, err)
		}
	}
	if _, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", []string{"../x"}); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("only: %v", err)
	}
}

func TestArchiveMustMatchSHA(t *testing.T) {
	c, f := newClient(t, fixture())
	f.Raw[shaA] = ghskillstest.Archive(shaB, fixture())
	if _, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil); err == nil || !strings.Contains(err.Error(), "not the one of commit "+shaA) {
		t.Errorf("wrong comment: %v", err)
	}
	// No global header at all.
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "r/SKILL.md", Mode: 0o644, Size: 2})
	_, _ = tw.Write([]byte("hi"))
	_ = tw.Close()
	f.Raw[shaA] = ghskillstest.GzipTar(buf.Bytes())
	if _, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil); err == nil || !strings.Contains(err.Error(), "not the one of commit") {
		t.Errorf("no header: %v", err)
	}
	// Not an archive at all.
	f.Raw[shaA] = []byte("not gzip")
	if _, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("garbage: %v", err)
	}
}

func TestFetchStatus(t *testing.T) {
	c, _ := newClient(t, fixture())
	_, err := c.Fetch(context.Background(), "acme/skillset", shaB[:40], "", nil)
	if err != nil {
		t.Fatal(err) // shaB is in the fake too
	}
	_, err = c.Fetch(context.Background(), "acme/skillset", strings.Repeat("1", 40), "", nil)
	if err == nil || !errors.Is(err, skills.ErrNotFound) {
		t.Errorf("unknown commit: %v", err)
	}
}

func TestGrouping(t *testing.T) {
	c, _ := newClient(t, append(fixture(),
		ghskillstest.Entry{Path: "lower/skill.md", Content: md("lower")},
		ghskillstest.Entry{Path: "skills/alpha/deep/er/file.txt", Content: []byte("x")},
		ghskillstest.Entry{Path: "skills/alpha/skill.md", Content: []byte("not special")},
		ghskillstest.Entry{Path: "skills/alpha/sub/skill.md", Content: []byte("fine")},
	))
	ctx := context.Background()
	tree, err := c.Fetch(ctx, "acme/skillset", shaA, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(paths(tree), ","); got != "delta,skills/alpha,skills/beta,tools/gamma" {
		t.Fatalf("skills = %s", got)
	}
	by := map[string]Found{}
	for _, s := range tree.Skills {
		by[s.Path] = s
	}
	a := by["skills/alpha"]
	if a.Folder != "alpha" || a.Parent != "skills" || string(a.Markdown) != string(md("alpha")) {
		t.Errorf("alpha = %+v", a)
	}
	var files []string
	for _, f := range a.Files {
		files = append(files, f.Path)
	}
	if got := strings.Join(files, ","); got != "deep/er/file.txt,notes.txt,scripts/run.sh,sub/skill.md" {
		t.Errorf("alpha files = %s", got)
	}
	if len(a.Problems) != 1 || !strings.HasPrefix(a.Problems[0], "skill.md: ") {
		t.Errorf("alpha problems = %v", a.Problems)
	}
	if d := by["delta"]; d.Folder != "delta" || d.Parent != "" {
		t.Errorf("delta = %+v", d)
	}
	if g := by["tools/gamma"]; g.Parent != "tools" || len(g.Files) != 0 {
		t.Errorf("gamma = %+v", g)
	}

	tree, err = c.Fetch(ctx, "acme/skillset", shaA, "skills", nil)
	if err != nil || strings.Join(paths(tree), ",") != "skills/alpha,skills/beta" {
		t.Errorf("folder skills: %v %v", paths(tree), err)
	}
	tree, err = c.Fetch(ctx, "acme/skillset", shaA, "skills/alpha", nil)
	if err != nil || strings.Join(paths(tree), ",") != "skills/alpha" {
		t.Errorf("folder alpha: %v %v", paths(tree), err)
	}
	tree, err = c.Fetch(ctx, "acme/skillset", shaA, "skills/alph", nil)
	if err != nil || len(tree.Skills) != 0 {
		t.Errorf("folder prefix is not a folder: %v %v", paths(tree), err)
	}
	tree, err = c.Fetch(ctx, "acme/skillset", shaA, "", []string{"tools/gamma", "skills/alpha", "nowhere"})
	if err != nil || strings.Join(paths(tree), ",") != "skills/alpha,tools/gamma" || len(tree.Skills[0].Files) != 4 {
		t.Errorf("only: %v %v", paths(tree), err)
	}
}

func TestRootSkillWithNestedSkills(t *testing.T) {
	c, _ := newClient(t, []ghskillstest.Entry{
		{Path: "SKILL.md", Content: md("root")},
		{Path: "ref/guide.md", Content: []byte("guide")},
		{Path: "skills/one/SKILL.md", Content: md("one")},
		{Path: "skills/one/a.txt", Content: []byte("a")},
		{Path: "skills/one/inner/SKILL.md", Content: md("inner")},
		{Path: "skills/one/inner/b.txt", Content: []byte("b")},
	})
	tree, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, s := range tree.Skills {
		for _, f := range s.Files {
			got[s.Path] = append(got[s.Path], f.Path)
		}
		if _, ok := got[s.Path]; !ok {
			got[s.Path] = nil
		}
	}
	want := map[string]string{".": "ref/guide.md", "skills/one": "a.txt", "skills/one/inner": "b.txt"}
	if len(got) != 3 {
		t.Fatalf("skills = %v", got)
	}
	for p, w := range want {
		if strings.Join(got[p], ",") != w {
			t.Errorf("%s files = %v, want %s", p, got[p], w)
		}
	}
	if r := tree.Skills[0]; r.Path != "." || r.Folder != "" || r.Parent != "" {
		t.Errorf("root = %+v", r)
	}
	// Narrowed to the nested skills only, the root skill still does not take their files.
	tree, err = c.Fetch(context.Background(), "acme/skillset", shaA, "", []string{"."})
	if err != nil || len(tree.Skills) != 1 || len(tree.Skills[0].Files) != 1 {
		t.Errorf("only root: %+v %v", tree, err)
	}
}

func TestExecutableFlag(t *testing.T) {
	c, _ := newClient(t, fixture())
	tree, err := c.Fetch(context.Background(), "acme/skillset", shaA, "skills/alpha", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range tree.Skills[0].Files {
		if f.Executable != (f.Path == "scripts/run.sh") {
			t.Errorf("%s executable = %v", f.Path, f.Executable)
		}
		if f.Size != int64(len(f.Content)) || len(f.SHA256) != 64 {
			t.Errorf("%s info = %+v", f.Path, f.FileInfo)
		}
	}
}

func TestLeftOut(t *testing.T) {
	long := strings.Repeat("d/", 254) + "xx" // with "s/" in front, 512 bytes
	entries := []ghskillstest.Entry{
		{Path: "s/SKILL.md", Content: md("s")},
		{Path: "s/ok.txt", Content: []byte("ok")},
		{Path: "s/link", Type: tar.TypeSymlink, Link: "ok.txt"},
		{Path: "s/hard", Type: tar.TypeLink, Link: "s/ok.txt"},
		{Path: "s/fifo", Type: tar.TypeFifo},
		{Path: "s/" + long + "y", Content: []byte("x")}, // 513 bytes
		{Path: "s/" + long, Content: []byte("x")},       // 512 bytes: fine
		{Path: "s/t/SKILL.md", Type: tar.TypeSymlink, Link: "../SKILL.md"},
		{Path: "../x", Content: []byte("x"), Raw: true},
		{Path: "/x", Content: []byte("x"), Raw: true},
		{Path: "owner-name-0123456/s/a/../b", Content: []byte("x"), Raw: true},
		{Path: "owner-name-0123456/s/a\\b", Content: []byte("x"), Raw: true},
		{Path: "owner-name-0123456/s/a\x01b", Content: []byte("x"), Raw: true},
	}
	c, _ := newClient(t, entries)
	tree, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Skills) != 1 {
		t.Fatalf("skills = %v", paths(tree))
	}
	s := tree.Skills[0]
	var files []string
	for _, f := range s.Files {
		files = append(files, f.Path)
	}
	if len(files) != 2 || files[0] != long || files[1] != "ok.txt" {
		t.Errorf("files = %q", files)
	}
	joined := strings.Join(s.Problems, "\n")
	for _, w := range []string{"link: symbolic link, left out", "hard: hard link, left out", "fifo: not a regular file, left out", "path longer than 512 bytes"} {
		if !strings.Contains(joined, w) {
			t.Errorf("problems lack %q:\n%s", w, joined)
		}
	}
	if len(s.Problems) != 4 {
		t.Errorf("problems = %v", s.Problems)
	}
	rj := strings.Join(tree.Problems, "\n")
	for _, w := range []string{"s/t/SKILL.md is a symbolic link, so s/t is not a skill", `"../x": unsafe path`, `"/x": unsafe path`, "a/../b", "unsafe path, left out"} {
		if !strings.Contains(rj, w) {
			t.Errorf("repository problems lack %q:\n%s", w, rj)
		}
	}
	if len(tree.Problems) != 6 {
		t.Errorf("repository problems = %v", tree.Problems)
	}
	for _, p := range append(tree.Problems, s.Problems...) {
		if strings.ContainsAny(p, "\x00\x01") || len(p) > 200 {
			t.Errorf("problem text is not safe to show: %q", p)
		}
	}
}

func TestLeftOutPerSkillLimits(t *testing.T) {
	entries := []ghskillstest.Entry{{Path: "s/SKILL.md", Content: md("s")}}
	for i := range 513 {
		entries = append(entries, ghskillstest.Entry{Path: "s/f/" + strconv.Itoa(1000+i), Content: []byte("x")})
	}
	entries = append(entries,
		ghskillstest.Entry{Path: "b/SKILL.md", Content: md("b")},
		ghskillstest.Entry{Path: "b/a-big", Content: bytes.Repeat([]byte("x"), 16<<20)},
		ghskillstest.Entry{Path: "b/z-one-more", Content: []byte("x")},
	)
	c, _ := newClient(t, entries)
	tree, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Found{}
	for _, s := range tree.Skills {
		by[s.Path] = s
	}
	s := by["s"]
	if len(s.Files) != 512 || len(s.Problems) != 1 || s.Problems[0] != "f/1512: more than 512 files in a skill, left out" {
		t.Errorf("s: %d files, %v", len(s.Files), s.Problems)
	}
	b := by["b"]
	if len(b.Files) != 1 || b.Files[0].Path != "a-big" || len(b.Problems) != 1 || b.Problems[0] != "z-one-more: more than 16 MiB of files in a skill, left out" {
		t.Errorf("b: %d files, %v", len(b.Files), b.Problems)
	}
}

func TestTimeoutDefaults(t *testing.T) {
	c := New(nil)
	if c.resolve != 15*time.Second || c.timeout != 30*time.Second {
		t.Errorf("timeouts = %s, %s", c.resolve, c.timeout)
	}
}

func TestOnlyIsBounded(t *testing.T) {
	c, _ := newClient(t, fixture())
	many := make([]string, 501)
	for i := range many {
		many[i] = "s" + strconv.Itoa(i)
	}
	if _, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", many); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("501 paths: %v", err)
	}
	if _, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", many[:500]); err != nil {
		t.Errorf("500 paths: %v", err)
	}
}

func TestLongSkillMDIsNamed(t *testing.T) {
	long := strings.Repeat("d/", 260) + "SKILL.md"
	c, _ := newClient(t, []ghskillstest.Entry{{Path: "s/SKILL.md", Content: md("s")}, {Path: long, Content: md("x")}})
	tree, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil)
	if err != nil || len(tree.Skills) != 1 || len(tree.Problems) != 1 || !strings.Contains(tree.Problems[0], "not a skill") {
		t.Errorf("%v %+v", err, tree)
	}
}

// peakHeap runs f and reports the highest heap in use that a poller saw.
func peakHeap(f func()) uint64 {
	runtime.GC()
	var peak uint64
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			peak = max(peak, m.HeapAlloc)
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	f()
	close(stop)
	<-done
	return peak
}

func TestHugeSizeAfterKeptFile(t *testing.T) {
	for _, size := range []int64{math.MaxInt64 - 5, math.MaxInt64, 1 << 62, 64 << 20} {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": shaA}})
		_ = tw.WriteHeader(&tar.Header{Name: "r/s/SKILL.md", Mode: 0o644, Size: 10})
		_, _ = tw.Write([]byte("0123456789"))
		_ = tw.WriteHeader(&tar.Header{Name: "r/s/big", Mode: 0o644, Size: size})
		gz := ghskillstest.GzipTar(buf.Bytes())
		var err error
		peak := peakHeap(func() { _, err = readArchive(bytes.NewReader(gz), shaA, "", nil, defaultLimits) })
		if err == nil || !errors.Is(err, skills.ErrInvalid) && size != 64<<20 {
			t.Errorf("size %d: %v", size, err)
		}
		if size != 64<<20 && !strings.Contains(err.Error(), "over 64 MiB") {
			t.Errorf("size %d: %v", size, err)
		}
		if peak > 160<<20 {
			t.Errorf("size %d: peak heap %d MiB", size, peak>>20)
		}
	}
}

func TestPeakHeapAtTheLimits(t *testing.T) {
	// A kept file of nearly the whole 64 MiB budget, in a stream of zeros.
	entries := []ghskillstest.Entry{{Path: "s/SKILL.md", Content: md("s")}, {Path: "s/big", Content: make([]byte, 63<<20)}}
	gz := ghskillstest.Archive(shaA, entries)
	var tree Tree
	var err error
	peak := peakHeap(func() { tree, err = readArchive(bytes.NewReader(gz), shaA, "", nil, defaultLimits) })
	if err != nil || len(tree.Skills) != 1 || len(tree.Skills[0].Problems) != 1 {
		t.Fatalf("%v %+v", err, tree.Skills)
	}
	if peak > 256<<20 { // generous: the file, its copy for the digest and slack
		t.Errorf("peak heap %d MiB", peak>>20)
	}
}

func TestDefaultLimits(t *testing.T) {
	want := limits{64 << 20, 256 << 20, 50000, 64 << 20, 500, 512, 16 << 20}
	if defaultLimits != want || New(nil).lim != want {
		t.Errorf("limits = %+v", defaultLimits)
	}
}

func fetchWith(t *testing.T, lim limits, entries []ghskillstest.Entry) (Tree, error) {
	t.Helper()
	c, _ := newClient(t, entries)
	c.lim = lim
	return c.Fetch(context.Background(), "acme/skillset", shaA, "", nil)
}

func TestLimits(t *testing.T) {
	small := defaultLimits
	t.Run("entry count", func(t *testing.T) {
		l := small
		l.entries = 5
		entries := []ghskillstest.Entry{{Path: "s/SKILL.md", Content: md("s")}}
		for i := range 20 {
			entries = append(entries, ghskillstest.Entry{Path: "s/f" + strconv.Itoa(i), Content: []byte("x")})
		}
		_, err := fetchWith(t, l, entries)
		if err == nil || err.Error() != "the archive has more than 5 entries" || !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("skill count", func(t *testing.T) {
		l := small
		l.skills = 2
		_, err := fetchWith(t, l, fixture())
		if err == nil || err.Error() != "the repository has more than 2 skills"+narrow {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("kept bytes", func(t *testing.T) {
		l := small
		l.kept = 1 << 20
		_, err := fetchWith(t, l, []ghskillstest.Entry{{Path: "s/SKILL.md", Content: md("s")}, {Path: "s/big", Content: bytes.Repeat([]byte("x"), 2<<20)}})
		if err == nil || err.Error() != "the files to keep are over 1 MiB"+narrow {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("unpacked", func(t *testing.T) {
		l := small
		l.unpacked = 1 << 20
		_, err := fetchWith(t, l, []ghskillstest.Entry{{Path: "s/SKILL.md", Content: md("s")}, {Path: "s/big", Content: bytes.Repeat([]byte("x"), 3<<20)}})
		if err == nil || err.Error() != "the archive is over 1 MiB unpacked" {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("compressed", func(t *testing.T) {
		l := small
		l.compressed = 1 << 20
		noise := make([]byte, 2<<20)
		var x uint32 = 1
		for i := range noise {
			x = x*1664525 + 1013904223
			noise[i] = byte(x >> 24)
		}
		_, err := fetchWith(t, l, []ghskillstest.Entry{{Path: "s/SKILL.md", Content: md("s")}, {Path: "s/noise", Content: noise}})
		if err == nil || err.Error() != "the archive is over 1 MiB compressed" {
			t.Errorf("err = %v", err)
		}
	})
}

// countingBody serves an endless gzip stream of zeros inside one huge tar
// entry and counts what was taken from it.
type countingBody struct {
	pr   *io.PipeReader
	read int64
}

func (c *countingBody) Read(p []byte) (int, error) {
	n, err := c.pr.Read(p)
	c.read += int64(n)
	return n, err
}
func (c *countingBody) Close() error { return c.pr.Close() }

type bombTransport struct{ body *countingBody }

func (b bombTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	pr, pw := io.Pipe()
	b.body.pr = pr
	go func() {
		zw := gzip.NewWriter(pw)
		tw := tar.NewWriter(zw)
		_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": shaA}})
		_ = tw.WriteHeader(&tar.Header{Name: "r/not-kept/zeros", Mode: 0o644, Size: 1 << 40})
		zero := make([]byte, 64<<10)
		for {
			if _, err := tw.Write(zero); err != nil {
				pw.CloseWithError(err)
				return
			}
		}
	}()
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: b.body, Request: r}, nil
}

func TestBombStopsEarly(t *testing.T) {
	body := &countingBody{}
	c := New(bombTransport{body})
	c.lim.unpacked = 8 << 20
	start := time.Now()
	_, err := c.Fetch(context.Background(), "acme/skillset", shaA, "skills", nil)
	if err == nil || !strings.Contains(err.Error(), "unpacked") {
		t.Fatalf("err = %v", err)
	}
	if body.read > 1<<20 {
		t.Errorf("read %d compressed bytes of an 8 MiB bomb", body.read)
	}
	if time.Since(start) > 10*time.Second {
		t.Error("too slow")
	}
}

// stallingBody serves its bytes, then blocks until the request context is done
// and ends with end, so the cut happens at a chosen byte on every OS.
type stallingBody struct {
	ctx  context.Context
	data []byte
	end  error
}

func (b *stallingBody) Read(p []byte) (int, error) {
	if len(b.data) > 0 {
		n := copy(p, b.data)
		b.data = b.data[n:]
		return n, nil
	}
	<-b.ctx.Done()
	return 0, b.end
}

func (b *stallingBody) Close() error { return nil }

// stallTransport answers the archive request with 200 and a cut of the
// archive, then stalls until the client gives up.
type stallTransport struct {
	rt   http.RoundTripper
	cut  func(archive []byte) []byte
	end  error
	arch []byte
}

func (s *stallTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "codeload.github.com" {
		return s.rt.RoundTrip(r)
	}
	return &http.Response{
		StatusCode: 200, Status: "200 OK", Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header:  http.Header{},
		Body:    &stallingBody{ctx: r.Context(), data: s.cut(s.arch), end: s.end},
		Request: r,
	}, nil
}

const timeoutText = "GitHub did not answer in time; try again"

func TestFetchTimeout(t *testing.T) {
	big := make([]byte, 64<<10)
	x := uint32(1)
	for i := range big {
		x = x*1664525 + 1013904223
		big[i] = byte(x >> 24)
	}
	entries := append(fixture(), ghskillstest.Entry{Path: "skills/alpha/big.bin", Content: big})
	arch := ghskillstest.Archive(shaA, entries)
	cases := map[string]func([]byte) []byte{
		"nothing sent":         func([]byte) []byte { return nil },
		"half a gzip header":   func(a []byte) []byte { return a[:5] },
		"gzip header only":     func(a []byte) []byte { return a[:10] },
		"inside the first tar": func(a []byte) []byte { return a[:40] },
		"inside a large entry": func(a []byte) []byte { return a[:len(a)/2] },
	}
	ends := map[string]error{
		"deadline":       context.DeadlineExceeded,
		"clean eof":      io.EOF,
		"unexpected eof": io.ErrUnexpectedEOF,
		"other error":    errors.New("connection reset"),
	}
	for cn, cut := range cases {
		for en, end := range ends {
			t.Run(cn+"/"+en, func(t *testing.T) {
				c, _ := newClient(t, entries)
				c.timeout = 100 * time.Millisecond
				c.http.Transport = &stallTransport{rt: c.http.Transport, cut: cut, end: end, arch: arch}
				_, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil)
				if err == nil || err.Error() != timeoutText {
					t.Errorf("err = %v", err)
				}
			})
		}
	}
}

func TestFetchTimeoutOverTheWire(t *testing.T) {
	arch := ghskillstest.Archive(shaA, fixture())
	for name, n := range map[string]int{"headers only": 0, "inside the gzip header": 5, "inside the stream": len(arch) / 2} {
		t.Run(name, func(t *testing.T) {
			c, f := newClient(t, fixture())
			c.timeout = 100 * time.Millisecond
			f.Override = func(w http.ResponseWriter, r *http.Request) bool {
				w.WriteHeader(200)
				_, _ = w.Write(arch[:n])
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
				}
				return true
			}
			_, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil)
			if err == nil || err.Error() != timeoutText {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestFetchBadArchiveIsNotATimeout(t *testing.T) {
	c, f := newClient(t, fixture())
	f.Raw[shaA] = []byte("this is not a gzip stream at all")
	_, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil)
	if err == nil || !errors.Is(err, skills.ErrInvalid) || err.Error() == timeoutText {
		t.Errorf("err = %v", err)
	}
}

func TestNothingOnDisk(t *testing.T) {
	ro := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", ro)
	t.Chdir(ro)
	c, _ := newClient(t, fixture())
	if _, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(ro); len(ents) != 0 {
		t.Errorf("files were written: %v", ents)
	}
}

func TestNoCredentials(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".netrc"), []byte("machine api.github.com login u password p\nmachine codeload.github.com login u password p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("GITHUB_TOKEN", "x")
	t.Setenv("GH_TOKEN", "x")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	c, f := newClient(t, fixture())
	if _, err := c.Resolve(context.Background(), "acme/skillset", "v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil); err != nil {
		t.Fatal(err)
	}
	for _, r := range f.Requests() {
		for _, h := range []string{"Authorization", "Cookie", "Proxy-Authorization"} {
			if r.Header.Get(h) != "" {
				t.Errorf("%s sent a %s header", r.Path, h)
			}
		}
	}
	// The default transport never uses a proxy, whatever the environment says.
	tr, ok := New(nil).http.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil || New(nil).http.Jar != nil {
		t.Error("default client may use a proxy or cookies")
	}
}

func TestOneFetchAtATime(t *testing.T) {
	c, f := newClient(t, fixture())
	c.timeout = 5 * time.Second
	inFlight, peak := 0, 0
	var mu = make(chan struct{}, 1)
	f.Override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Host != "codeload.github.com" {
			return false
		}
		mu <- struct{}{}
		inFlight++
		peak = max(peak, inFlight)
		<-mu
		time.Sleep(50 * time.Millisecond)
		mu <- struct{}{}
		inFlight--
		<-mu
		return false
	}
	done := make(chan error, 3)
	for range 3 {
		go func() { _, err := c.Fetch(context.Background(), "acme/skillset", shaA, "", nil); done <- err }()
	}
	for range 3 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if peak != 1 {
		t.Errorf("peak fetches in flight = %d", peak)
	}
}

func FuzzReadArchive(f *testing.F) {
	f.Add(ghskillstest.Tar(shaA, fixture()))
	f.Add(ghskillstest.Tar(shaA, []ghskillstest.Entry{
		{Path: "SKILL.md", Content: md("r")}, {Path: "a/SKILL.md", Type: tar.TypeSymlink, Link: "x"},
		{Path: "../x", Raw: true}, {Path: "a/b/../c", Raw: true, Content: []byte("x")}, {Path: "p/h", Type: tar.TypeLink, Link: "q"},
	}))
	f.Add([]byte{})
	f.Add(bytes.Repeat([]byte{0}, 1024))
	lim := limits{compressed: 1 << 20, unpacked: 1 << 20, entries: 100, kept: 1 << 20, skills: 10, skillFiles: 5, skillBytes: 1 << 10}
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, folder := range []string{"", "skills"} {
			for _, only := range [][]string{nil, {"."}} {
				tree, err := readArchive(bytes.NewReader(ghskillstest.GzipTar(data)), shaA, folder, only, lim)
				check(t, tree, err, lim)
			}
		}
	})
}

func FuzzReadGzip(f *testing.F) {
	f.Add(ghskillstest.Archive(shaA, fixture()))
	f.Add([]byte{0x1f, 0x8b, 8, 0})
	lim := limits{compressed: 1 << 20, unpacked: 1 << 20, entries: 100, kept: 1 << 20, skills: 10, skillFiles: 5, skillBytes: 1 << 10}
	f.Fuzz(func(t *testing.T, data []byte) {
		tree, err := readArchive(bytes.NewReader(data), shaA, "", nil, lim)
		check(t, tree, err, lim)
	})
}

// check holds for any archive: an error is one of ours, and what came back is
// clean.
func check(t *testing.T, tree Tree, err error, lim limits) {
	t.Helper()
	if err != nil {
		var ge *Error
		if !errors.As(err, &ge) {
			t.Fatalf("error is not an *Error: %v", err)
		}
		return
	}
	for _, s := range tree.Skills {
		if s.Path != "." && !repoPathOK(s.Path) {
			t.Fatalf("unsafe skill path %q", s.Path)
		}
		if len(s.Files) > lim.skillFiles {
			t.Fatalf("%d files", len(s.Files))
		}
		var total int64
		for _, f := range s.Files {
			total += int64(len(f.Content))
			if !skills.ValidFilePath(f.Path) {
				t.Fatalf("unsafe file path %q", f.Path)
			}
		}
		if total > lim.skillBytes {
			t.Fatalf("%d bytes", total)
		}
	}
}
