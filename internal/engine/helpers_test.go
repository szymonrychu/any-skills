package engine_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

const tenantB skills.TenantID = "b"

// Principals of tenant a, by the groups of newEngine's access block.
func writer() skills.Principal { return who(tenantA, "w") }
func reader() skills.Principal { return who(tenantA, "r") }
func admin() skills.Principal {
	return skills.Principal{Subject: "root", Name: "root", TenantID: tenantA, Groups: []string{"adm"}, Admin: true}
}

// newPostgresEngine opens an engine on an emptied database from
// ANY_SKILLS_TEST_POSTGRES_URL, or skips.
func newPostgresEngine(t *testing.T, edit ...func(*config.Config)) *engine.Engine {
	t.Helper()
	url := os.Getenv("ANY_SKILLS_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("ANY_SKILLS_TEST_POSTGRES_URL not set; the Postgres run is in CI")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec("DROP SCHEMA public CASCADE; CREATE SCHEMA public"); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Database = config.Database{Driver: "postgres", URL: url}
	cfg.Access = config.Access{Readers: []string{"r"}, Writers: []string{"w"}, Admins: []string{"adm"}}
	for _, f := range edit {
		f(&cfg)
	}
	e, err := engine.New(t.Context(), &cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

// onBoth runs fn on a fresh SQLite engine and on a fresh Postgres one.
func onBoth(t *testing.T, fn func(t *testing.T, e *engine.Engine), edit ...func(*config.Config)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) { defer guard(t); fn(t, newEngine(t, edit...)) })
	t.Run("postgres", func(t *testing.T) { defer guard(t); fn(t, newPostgresEngine(t, edit...)) })
}

// failure carries an error from must to guard.
type failure struct{ err error }

// must returns v, or stops the test (through guard) with err. It takes the result
// of a call as it is, which a helper with t as another argument could not.
func must[T any](v T, err error) T {
	if err != nil {
		panic(failure{err})
	}
	return v
}

// guard, deferred first in a test, reports what must stopped the test with.
func guard(t *testing.T) {
	t.Helper()
	if r := recover(); r != nil {
		if f, ok := r.(failure); ok {
			t.Fatal(f.err)
		}
		panic(r)
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// mk creates a skill in the category with the markdown, as the writer.
func mk(t *testing.T, e *engine.Engine, name, category, markdown string) skills.Draft {
	t.Helper()
	if _, err := e.CreateCategory(t.Context(), writer(), category); err != nil && !errors.Is(err, skills.ErrExists) {
		t.Fatal(err)
	}
	return must(e.CreateSkill(t.Context(), writer(), skills.SkillInput{Name: name, Description: "About " + name, Category: category, Markdown: markdown}))
}

// refusal is the text of err, which must be a Refusal of kind.
func refusal(t *testing.T, err, kind error) string {
	t.Helper()
	var r *skills.Refusal
	if !errors.As(err, &r) || !errors.Is(err, kind) {
		t.Fatalf("err = %#v, want a Refusal of kind %v", err, kind)
	}
	return r.Text
}

// wantText checks the whole text of err and that it is of kind.
func wantText(t *testing.T, err error, kind error, text string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want %q", text)
	}
	if !errors.Is(err, kind) || err.Error() != text {
		t.Fatalf("err = %q (is %v: %v), want %q of kind %v", err.Error(), kind, errors.Is(err, kind), text, kind)
	}
}

func names(list []skills.SkillSummary) []string {
	out := []string{}
	for _, s := range list {
		out = append(out, s.Name)
	}
	return out
}

func idOf(t *testing.T, e *engine.Engine, name string) skills.SkillID {
	t.Helper()
	for _, d := range must(e.DeletedSkills(t.Context(), admin())) {
		if d.Name == name {
			return d.ID
		}
	}
	t.Fatalf("no deleted skill %s", name)
	return 0
}

// publish publishes the draft of name as it is now and checks the version number.
func publish(t *testing.T, e *engine.Engine, p skills.Principal, name string, version int) {
	t.Helper()
	d := must(e.GetDraft(t.Context(), p, name))
	v := must(e.Publish(t.Context(), p, name, skills.PublishInput{DraftRev: d.DraftRev}))
	if v.Version != version {
		t.Fatalf("%s published as version %d, want %d", name, v.Version, version)
	}
}

// putFile sets a draft file on the current draft revision.
func putFile(t *testing.T, e *engine.Engine, p skills.Principal, name, path string, content []byte) {
	t.Helper()
	d := must(e.GetDraft(t.Context(), p, name))
	must(e.PutFile(t.Context(), p, name, skills.FileInput{Path: path, Content: content, DraftRev: d.DraftRev}))
}

// fill replaces the draft text of name with markdown, as an import of an
// outline does.
func fill(e *engine.Engine, p skills.Principal, name, markdown string) error {
	d, err := e.GetDraft(context.Background(), p, name)
	if err != nil {
		return err
	}
	_, err = e.ImportOutline(context.Background(), p, name, "SKILL.md", markdown, d.DraftRev)
	return err
}
