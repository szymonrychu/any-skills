package ociexport_test

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/ociexport"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func newEngine(t *testing.T) *engine.Engine {
	t.Helper()
	cfg := config.Default()
	cfg.Database = config.Database{Driver: "sqlite", URL: "file:" + filepath.Join(t.TempDir(), "skills.db")}
	e, err := engine.New(t.Context(), &cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

type failure struct{ err error }

func must[T any](v T, err error) T {
	if err != nil {
		panic(failure{err})
	}
	return v
}

func guard(t *testing.T) {
	t.Helper()
	if r := recover(); r != nil {
		if f, ok := r.(failure); ok {
			t.Fatal(f.err)
		}
		panic(r)
	}
}

func publishSkill(t *testing.T, e *engine.Engine, name, category, text string) {
	t.Helper()
	ctx, p := t.Context(), e.LocalPrincipal()
	if _, err := e.GetDraft(ctx, p, name); err != nil {
		if _, err := e.CreateCategory(ctx, p, category); err != nil && !errors.Is(err, skills.ErrExists) {
			t.Fatal(err)
		}
		must(e.CreateSkill(ctx, p, skills.SkillInput{Name: name, Description: "About " + name, Category: category, Markdown: "# " + name + "\n"}))
	}
	d := must(e.GetDraft(ctx, p, name))
	must(e.PutFile(ctx, p, name, skills.FileInput{Path: "extra.txt", Content: []byte(text), DraftRev: d.DraftRev}))
	d = must(e.GetDraft(ctx, p, name))
	must(e.Publish(ctx, p, name, skills.PublishInput{DraftRev: d.DraftRev}))
}

func summaryOf(t *testing.T, e *engine.Engine, name string) skills.SkillSummary {
	t.Helper()
	for _, s := range must(e.Skills(t.Context(), e.LocalPrincipal(), skills.SkillFilter{})) {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no skill %s", name)
	return skills.SkillSummary{}
}

func filesOf(t *testing.T, ref string) map[string]string {
	t.Helper()
	img, err := remote.Image(must(name.ParseReference(ref)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	tr := tar.NewReader(mutate.Extract(img))
	for h, err := tr.Next(); err == nil; h, err = tr.Next() {
		if h.Typeflag == tar.TypeReg {
			out[h.Name] = string(must(io.ReadAll(tr)))
		}
	}
	return out
}

// badName serves a header the exporter cannot normalize for one skill.
type badName struct{ *engine.Engine }

func (b badName) GetSkill(ctx context.Context, p skills.Principal, n string, v int) (skills.SkillDoc, error) {
	d, err := b.Engine.GetSkill(ctx, p, n, v)
	if n == "bad" {
		d.Markdown = "---\nname: Bad_Name\ndescription: d\n---\n# bad\n"
	}
	return d, err
}

type fixture struct {
	e      *engine.Engine
	host   string
	down   atomic.Bool
	pushes atomic.Int32
	x      *ociexport.Exporter
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{e: newEngine(t)}
	reg := registry.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/manifests/") {
			f.pushes.Add(1)
		}
		reg.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	f.host = strings.TrimPrefix(srv.URL, "http://")
	f.x = &ociexport.Exporter{Engine: badName{f.e}, Registry: f.host, Repository: "skills", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return f
}

func (f *fixture) pass(t *testing.T) {
	t.Helper()
	f.pushes.Store(0)
	if err := f.x.Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestBundlesPerCategory(t *testing.T) {
	defer guard(t)
	f := newFixture(t)
	e, host, down, pushes := f.e, f.host, &f.down, &f.pushes
	pass := func() { t.Helper(); f.pass(t) }

	publishSkill(t, e, "a", "eng-tools", "one")
	publishSkill(t, e, "b", "eng-tools", "bee")
	publishSkill(t, e, "c", "ops", "one")
	pass()
	a, b, c := summaryOf(t, e, "a"), summaryOf(t, e, "b"), summaryOf(t, e, "c")
	if !strings.HasPrefix(a.Artifact, host+"/skills/default/categories/eng-tools@sha256:") || a.Artifact != b.Artifact || a.ArtifactPath != "a" || b.ArtifactPath != "b" {
		t.Fatalf("a = %q %q, b = %q %q", a.Artifact, a.ArtifactPath, b.Artifact, b.ArtifactPath)
	}
	if c.Artifact == a.Artifact || !strings.Contains(c.Artifact, "/categories/ops@") || pushes.Load() != 2 {
		t.Fatalf("c = %q, pushes = %d", c.Artifact, pushes.Load())
	}
	files := filesOf(t, a.Artifact)
	if files["b/extra.txt"] != "bee" || files["a/extra.txt"] != "one" || !strings.Contains(files["a/SKILL.md"], "name: a\n") || !strings.Contains(files["b/SKILL.md"], "description: About b") {
		t.Fatalf("files = %v", files)
	}
	desc, err := remote.Head(must(name.ParseReference(host + "/skills/default/categories/eng-tools:d-" + a.Artifact[strings.Index(a.Artifact, "@sha256:")+8:][:12])))
	if err != nil || host+"/skills/default/categories/eng-tools@"+desc.Digest.String() != a.Artifact {
		t.Fatalf("digest tag serves %v (%v)", desc, err)
	}

	pass()
	if pushes.Load() != 0 {
		t.Fatalf("idle pass pushed %d", pushes.Load())
	}

	publishSkill(t, e, "a", "eng-tools", "two")
	pass()
	a2, b2, c2 := summaryOf(t, e, "a"), summaryOf(t, e, "b"), summaryOf(t, e, "c")
	if a2.Artifact == a.Artifact || b2.Artifact != a2.Artifact || c2.Artifact != c.Artifact || pushes.Load() != 1 {
		t.Fatalf("after a v2: a=%q b=%q c=%q pushes=%d", a2.Artifact, b2.Artifact, c2.Artifact, pushes.Load())
	}

	publishSkill(t, e, "bad", "ops", "x")
	pass()
	if c3 := summaryOf(t, e, "c"); c3.Artifact != c.Artifact || summaryOf(t, e, "bad").Artifact != "" {
		t.Fatalf("c = %q, bad = %q", c3.Artifact, summaryOf(t, e, "bad").Artifact)
	}
	if files := filesOf(t, summaryOf(t, e, "c").Artifact); files["bad/SKILL.md"] != "" || files["c/SKILL.md"] == "" {
		t.Fatalf("files = %v", files)
	}

	publishSkill(t, e, "b", "eng-tools", "three")
	down.Store(true)
	pass()
	if got := summaryOf(t, e, "b").Artifact; got != "" {
		t.Fatalf("recorded %q while the registry was down", got)
	}
	down.Store(false)
	pass()
	b3 := summaryOf(t, e, "b")
	if b3.Artifact == "" || b3.Artifact == b2.Artifact || summaryOf(t, e, "a").Artifact != b3.Artifact || filesOf(t, b3.Artifact)["b/extra.txt"] != "three" {
		t.Fatalf("not exported after the registry came back: %q", b3.Artifact)
	}
}

func TestBundleFollowsTheSkill(t *testing.T) {
	defer guard(t)
	ops, bb := "ops", "bb"
	cases := []struct {
		name     string
		change   func(ctx context.Context, e *engine.Engine, p skills.Principal)
		skill    string // the skill after the change
		dir      string // its directory in the bundle
		category string
		old      string // a skill in the category it left; its bundle must not hold the old directory
		gone     string // the directory that is no longer there
	}{
		{"move", func(ctx context.Context, e *engine.Engine, p skills.Principal) {
			must(e.UpdateSkill(ctx, p, "b", skills.SkillPatch{Rev: must(e.GetDraft(ctx, p, "b")).Rev, Category: &ops}))
		}, "b", "b", "ops", "a", "b/SKILL.md"},
		{"rename", func(ctx context.Context, e *engine.Engine, p skills.Principal) {
			n := "ay"
			must(e.UpdateSkill(ctx, p, "a", skills.SkillPatch{Rev: must(e.GetDraft(ctx, p, "a")).Rev, Name: &n}))
		}, "ay", "ay", "eng-tools", "b", "a/SKILL.md"},
		{"undelete under a new name and category", func(ctx context.Context, e *engine.Engine, p skills.Principal) {
			if err := e.DeleteSkill(ctx, p, "b", must(e.GetDraft(ctx, p, "b")).Rev); err != nil {
				panic(failure{err})
			}
			d := must(e.DeletedSkills(ctx, p))
			must(e.UndeleteSkill(ctx, p, d[0].ID, skills.UndeleteInput{Name: bb, Category: ops}))
		}, "bb", "bb", "ops", "a", "b/SKILL.md"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			defer guard(t)
			f := newFixture(t)
			publishSkill(t, f.e, "a", "eng-tools", "one")
			publishSkill(t, f.e, "b", "eng-tools", "bee")
			publishSkill(t, f.e, "c", "ops", "see")
			f.pass(t)
			c.change(t.Context(), f.e, f.e.LocalPrincipal())
			f.pass(t)
			s, left := summaryOf(t, f.e, c.skill), summaryOf(t, f.e, c.old)
			if !strings.Contains(s.Artifact, "/categories/"+c.category+"@") || s.ArtifactPath != c.dir || filesOf(t, s.Artifact)[c.dir+"/SKILL.md"] == "" {
				t.Fatalf("%s: artifact %q path %q", c.skill, s.Artifact, s.ArtifactPath)
			}
			if files := filesOf(t, left.Artifact); files[c.gone] != "" {
				t.Fatalf("the bundle of %s still holds %s", c.old, c.gone)
			}
		})
	}
}

func TestToolRenameReExportsTheBundle(t *testing.T) {
	defer guard(t)
	f := newFixture(t)
	ctx, p := t.Context(), f.e.LocalPrincipal()
	if err := f.e.ToolSync(ctx, p, "any-agents", []skills.ToolIn{{Name: "old-name"}}); err != nil {
		t.Fatal(err)
	}
	must(f.e.CreateCategory(ctx, p, "eng-tools"))
	must(f.e.CreateSkill(ctx, p, skills.SkillInput{Name: "a", Description: "About a", Category: "eng-tools", Markdown: "# a\n\nUse [[tool:any-agents/old-name]].\n"}))
	must(f.e.Publish(ctx, p, "a", skills.PublishInput{DraftRev: must(f.e.GetDraft(ctx, p, "a")).DraftRev}))
	f.pass(t)
	before := summaryOf(t, f.e, "a")
	if !strings.Contains(filesOf(t, before.Artifact)["a/SKILL.md"], "`old-name` (any-agents)") {
		t.Fatalf("first bundle = %q", filesOf(t, before.Artifact)["a/SKILL.md"])
	}

	if err := f.e.ToolRename(ctx, p, "any-agents", "old-name", "new-name"); err != nil {
		t.Fatal(err)
	}
	f.pass(t)
	after := summaryOf(t, f.e, "a")
	if after.Artifact == before.Artifact || !strings.Contains(filesOf(t, after.Artifact)["a/SKILL.md"], "`new-name` (any-agents)") {
		t.Fatalf("after rename: %q, %q", after.Artifact, filesOf(t, after.Artifact)["a/SKILL.md"])
	}
}
