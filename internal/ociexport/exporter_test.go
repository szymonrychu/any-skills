package ociexport_test

import (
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

func publishSkill(t *testing.T, e *engine.Engine, name, text string) {
	t.Helper()
	ctx, p := t.Context(), e.LocalPrincipal()
	if _, err := e.GetDraft(ctx, p, name); err != nil {
		if _, err := e.CreateCategory(ctx, p, "git"); err != nil && !errors.Is(err, skills.ErrExists) {
			t.Fatal(err)
		}
		must(e.CreateSkill(ctx, p, skills.SkillInput{Name: name, Description: "About " + name, Category: "git", Markdown: text}))
	} else {
		d := must(e.GetDraft(ctx, p, name))
		must(e.PutFile(ctx, p, name, skills.FileInput{Path: "extra.txt", Content: []byte(text), DraftRev: d.DraftRev}))
	}
	d := must(e.GetDraft(ctx, p, name))
	must(e.Publish(ctx, p, name, skills.PublishInput{DraftRev: d.DraftRev}))
}

func artifactOf(t *testing.T, e *engine.Engine, name string) string {
	t.Helper()
	for _, s := range must(e.Skills(t.Context(), e.LocalPrincipal(), skills.SkillFilter{})) {
		if s.Name == name {
			return s.Artifact
		}
	}
	t.Fatalf("no skill %s", name)
	return ""
}

func TestExportsCurrentVersions(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	reg := registry.New()
	var down atomic.Bool
	var pushes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/manifests/") {
			pushes.Add(1)
		}
		reg.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	x := &ociexport.Exporter{Engine: e, Registry: host, Repository: "skills", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	publishSkill(t, e, "a", "# A\r\n\r\nText.\r\n")
	publishSkill(t, e, "b", "# B\r\n\r\nText.\r\n")
	if err := x.Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	a1, b1 := artifactOf(t, e, "a"), artifactOf(t, e, "b")
	if !strings.HasPrefix(a1, host+"/skills/default/a@sha256:") || !strings.HasPrefix(b1, host+"/skills/default/b@sha256:") {
		t.Fatalf("artifacts = %q, %q", a1, b1)
	}
	desc, err := remote.Head(must(name.ParseReference(host + "/skills/default/a:v1")))
	if err != nil || host+"/skills/default/a@"+desc.Digest.String() != a1 {
		t.Fatalf("tag v1 serves %v (%v), artifact %s", desc, err, a1)
	}
	if pushes.Load() != 2 {
		t.Fatalf("pushes = %d, want 2", pushes.Load())
	}

	publishSkill(t, e, "a", "second")
	pushes.Store(0)
	if err := x.Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	if a2 := artifactOf(t, e, "a"); a2 == "" || a2 == a1 || artifactOf(t, e, "b") != b1 || pushes.Load() != 1 {
		t.Fatalf("after v2: a=%q b=%q pushes=%d", a2, artifactOf(t, e, "b"), pushes.Load())
	}

	publishSkill(t, e, "b", "second")
	down.Store(true)
	if err := x.Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := artifactOf(t, e, "b"); got != "" {
		t.Fatalf("recorded %q while the registry was down", got)
	}
	down.Store(false)
	if err := x.Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := artifactOf(t, e, "b"); got == "" || got == b1 {
		t.Fatalf("not exported after the registry came back: %q", got)
	}
}
