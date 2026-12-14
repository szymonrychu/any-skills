package engine_test

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"sync"
	"testing"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// newPostgresEngine opens an engine on ANY_SKILLS_TEST_POSTGRES_URL in a private
// schema, so it cannot clash with the store and migration suites that empty
// the public one. Without the variable the test is skipped (CI sets it).
func newPostgresEngine(t *testing.T) *engine.Engine {
	t.Helper()
	raw := os.Getenv("ANY_SKILLS_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("ANY_SKILLS_TEST_POSTGRES_URL not set; the Postgres engine tests run in CI")
	}
	db, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec("DROP SCHEMA IF EXISTS engine_race CASCADE; CREATE SCHEMA engine_race"); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", "engine_race")
	u.RawQuery = q.Encode()
	cfg := config.Default()
	cfg.Database = config.Database{Driver: "postgres", URL: u.String()}
	cfg.Access = config.Access{Readers: []string{"r"}, Writers: []string{"w"}, Approvers: []string{"ap"}, Admins: []string{"adm"}}
	e, err := engine.New(t.Context(), &cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

// race runs a and b at the same time and returns their errors.
func race(a, b func() error) (error, error) {
	var wg sync.WaitGroup
	var ea, eb error
	wg.Add(2)
	go func() { defer wg.Done(); ea = a() }()
	go func() { defer wg.Done(); eb = b() }()
	wg.Wait()
	return ea, eb
}

func TestConcurrentRetirementsOfOneSpecSerialize(t *testing.T) {
	e := newPostgresEngine(t)
	ctx := t.Context()
	must(e.CreateSpec(ctx, writer, skills.SpecInput{Name: "s", Title: "T"}))
	one := 1
	for i := 0; i < 25; i++ {
		a, b := newDecision(t, e, "s", "a?"), newDecision(t, e, "s", "b?")

		// A replaced by B while B is replaced by A: one must lose
		ea, eb := race(
			func() error { _, err := e.Decide(ctx, writer, a.ID, skills.DecideInput{ReplacedBy: b.ID}); return err },
			func() error { _, err := e.Decide(ctx, writer, b.ID, skills.DecideInput{ReplacedBy: a.ID}); return err })
		if (ea == nil) == (eb == nil) {
			t.Fatalf("round %d: both outcomes %v and %v; exactly one replacement may succeed", i, ea, eb)
		}
		if err := errors.Join(ea, eb); !errors.Is(err, skills.ErrConflict) {
			t.Fatalf("round %d: the loser got %v, want a conflict", i, err)
		}

		// two replacements of one decision: one wins
		c, d1, d2 := newDecision(t, e, "s", "c?"), newDecision(t, e, "s", "d1?"), newDecision(t, e, "s", "d2?")
		ea, eb = race(
			func() error { _, err := e.Decide(ctx, writer, c.ID, skills.DecideInput{ReplacedBy: d1.ID}); return err },
			func() error { _, err := e.Decide(ctx, writer, c.ID, skills.DecideInput{ReplacedBy: d2.ID}); return err })
		if (ea == nil) == (eb == nil) {
			t.Fatalf("round %d: both outcomes %v and %v; one replacement of c may succeed", i, ea, eb)
		}

		// an answer racing a withdraw: the withdraw always lands; an answer after
		// it is refused, an answer before it is kept
		f := newDecision(t, e, "s", "f?")
		ea, eb = race(
			func() error { _, err := e.Decide(ctx, writer, f.ID, skills.DecideInput{Chosen: &one}); return err },
			func() error { _, err := e.Decide(ctx, writer, f.ID, skills.DecideInput{Withdraw: true}); return err })
		if eb != nil || (ea != nil && !errors.Is(ea, skills.ErrConflict)) {
			t.Fatalf("round %d: answer gave %v, withdraw gave %v", i, ea, eb)
		}

		// adding a decision that replaces X while X is replaced by Y
		x, y := newDecision(t, e, "s", "x?"), newDecision(t, e, "s", "y?")
		ea, eb = race(
			func() error {
				_, err := e.AddDecision(ctx, writer, "s", skills.DecisionInput{Question: "n?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Replaces: x.ID})
				return err
			},
			func() error { _, err := e.Decide(ctx, writer, x.ID, skills.DecideInput{ReplacedBy: y.ID}); return err })
		if (ea == nil) == (eb == nil) {
			t.Fatalf("round %d: replaces and replaced_by both gave %v and %v", i, ea, eb)
		}
	}
}
