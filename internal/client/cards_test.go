package client_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/client"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// realServe serves a real engine through the api and returns a client for it
// with a spec "s" already created.
func realServe(t *testing.T) *client.Service {
	t.Helper()
	cfg := config.Default()
	cfg.Database = config.Database{Driver: "sqlite", URL: "file:" + filepath.Join(t.TempDir(), "skills.db")}
	e, err := engine.New(context.Background(), &cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	ts := httptest.NewServer(api.New(api.Options{Service: e, Auth: api.Local(e.LocalPrincipal())}).Handler())
	t.Cleanup(ts.Close)
	c, err := client.New(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateSpec(t.Context(), skills.Principal{}, skills.SpecInput{Name: "s", Title: "S"}); err != nil {
		t.Fatal(err)
	}
	return c
}

func titles(ns []skills.OutlineNode) string {
	var parts []string
	for _, n := range ns {
		s := n.Title
		if len(n.Children) > 0 {
			s += "(" + titles(n.Children) + ")"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " ")
}

// res holds a call's result so a multi-value return can be checked with must.
type res[T any] struct {
	v   T
	err error
}

func of[T any](v T, err error) res[T] { return res[T]{v, err} }

// must returns the value, or fails the test on the error.
func (r res[T]) must(t *testing.T) T {
	t.Helper()
	if r.err != nil {
		t.Fatal(r.err)
	}
	return r.v
}

func TestCardEditsRoundTrip(t *testing.T) {
	ctx, none, c := t.Context(), skills.Principal{}, realServe(t)
	key := skills.CardKey{Kind: skills.DocPlan}
	root := of(c.AddCard(ctx, none, "s", skills.CardInput{Kind: skills.DocPlan, Title: "root"})).must(t)
	a := of(c.AddCard(ctx, none, "s", skills.CardInput{Kind: skills.DocPlan, Parent: root.ID, Title: "a", Body: "hello world"})).must(t)
	b := of(c.AddCard(ctx, none, "s", skills.CardInput{Kind: skills.DocPlan, Parent: root.ID, Position: 1, Title: "b"})).must(t)
	title := "A"
	if got := of(c.UpdateCard(ctx, none, "s", a.ID, skills.CardPatch{Title: &title})).must(t); got.Title != "A" {
		t.Fatalf("update title %q", got.Title)
	}
	tail := of(c.SplitCard(ctx, none, "s", a.ID, 5, "tail")).must(t)
	if tail.Body != " world" {
		t.Fatalf("split tail body %q", tail.Body)
	}
	if got := of(c.JoinCard(ctx, none, "s", tail.ID)).must(t); got.ID != a.ID || !strings.Contains(got.Body, "hello") {
		t.Fatalf("join returned %+v", got)
	}
	of(c.MoveCard(ctx, none, "s", b.ID, a.ID, 0)).must(t)
	if got := titles(of(c.Outline(ctx, none, "s", key)).must(t)); got != "root(A(b))" {
		t.Fatalf("outline %q", got)
	}
	if err := c.DeleteCard(ctx, none, "s", a.ID); err != nil {
		t.Fatal(err)
	}
	if got := titles(of(c.Outline(ctx, none, "s", key)).must(t)); got != "root" {
		t.Fatalf("outline after delete %q", got)
	}
}

func TestExplodeCardRoundTrip(t *testing.T) {
	ctx, none, c := t.Context(), skills.Principal{}, realServe(t)
	root := of(c.AddCard(ctx, none, "s", skills.CardInput{Kind: skills.DocPlan, Title: "root", Body: "Intro.\n\n## Goal\n\nShip.\n\n### Detail\n\nd\n\n## Scope\n\nIn.\n"})).must(t)
	got := of(c.ExplodeCard(ctx, none, "s", root.ID, 2)).must(t)
	if len(got) != 2 || got[0].Title != "Goal" || got[0].Parent != root.ID || got[1].Title != "Scope" || !strings.Contains(got[0].Body, "### Detail") {
		t.Fatalf("explode returned %+v", got)
	}
	if got := titles(of(c.Outline(ctx, none, "s", skills.CardKey{Kind: skills.DocPlan})).must(t)); got != "root(Goal Scope)" {
		t.Fatalf("outline %q", got)
	}
}

func TestCardTreeAndPublishRoundTrip(t *testing.T) {
	ctx, none, c := t.Context(), skills.Principal{}, realServe(t)
	key := skills.CardKey{Kind: skills.DocResearch, Topic: "x"}
	if got := of(c.Outline(ctx, none, "s", key)).must(t); len(got) != 0 {
		t.Fatalf("empty tree outline %+v", got)
	}
	nodes := []skills.CardNode{{Title: "root", Children: []skills.CardNode{{Title: "one", Body: "1"}, {Title: "two", Body: "2"}}}}
	if got := of(c.AddCardTree(ctx, none, "s", key, 0, 0, nodes)).must(t); len(got) != 3 {
		t.Fatalf("tree added %d cards, want 3", len(got))
	}
	if got := titles(of(c.Outline(ctx, none, "s", key)).must(t)); got != "root(one two)" {
		t.Fatalf("outline %q", got)
	}
	d := of(c.PublishOutline(ctx, none, "s", key, nil, "n")).must(t)
	if d.Kind != skills.DocResearch || d.Topic != "x" || !strings.Contains(d.Body, "one") {
		t.Fatalf("published %+v", d)
	}
}

func TestCardPublishErrorsAndHeader(t *testing.T) {
	ctx, none, c := t.Context(), skills.Principal{}, realServe(t)
	plan := skills.CardKey{Kind: skills.DocImplPlan}
	nodes := []skills.CardNode{{Title: "step", Body: "do it"}}
	header := &skills.ImplPlan{Goal: "g", Architecture: "a", TechStack: "t"}
	of(c.AddCardTree(ctx, none, "s", plan, 0, 0, nodes)).must(t)
	for _, tc := range []struct {
		name string
		run  func() error
	}{
		{"missing card", func() error {
			_, err := c.UpdateCard(ctx, none, "s", 99, skills.CardPatch{Body: new(string)})
			return err
		}},
		{"empty tree publish", func() error {
			_, err := c.PublishOutline(ctx, none, "s", skills.CardKey{Kind: skills.DocPlan}, nil, "")
			return err
		}},
		{"impl_plan without header or prior version", func() error {
			_, err := c.PublishOutline(ctx, none, "s", plan, nil, "")
			return err
		}},
	} {
		want := skills.ErrInvalid
		if tc.name == "missing card" {
			want = skills.ErrNotFound
		}
		if err := tc.run(); !errors.Is(err, want) {
			t.Errorf("%s: err %v, want %v", tc.name, err, want)
		}
	}
	d, err := c.PublishOutline(ctx, none, "s", plan, header, "n")
	if err != nil {
		t.Fatal(err)
	}
	if d.ImplPlan == nil || d.ImplPlan.Goal != "g" || d.ImplPlan.TechStack != "t" {
		t.Fatalf("header did not round-trip: %+v", d.ImplPlan)
	}
}

func TestCustomKindDocAndImportRoundTrip(t *testing.T) {
	ctx, none, c := t.Context(), skills.Principal{}, realServe(t)
	d := of(c.PutDoc(ctx, none, "s", skills.DocInput{Kind: "adr", Body: "# ADR 1\n\n## Context\n\nc\n"})).must(t)
	if d.Kind != "adr" || d.Version != 1 {
		t.Fatalf("put %+v", d)
	}
	key := skills.CardKey{Kind: "adr"}
	if got := titles(of(c.Outline(ctx, none, "s", key)).must(t)); got != "ADR 1(Context)" {
		t.Fatalf("outline %q", got)
	}
	cards := of(c.ImportOutline(ctx, none, "s", skills.OutlineImport{CardKey: key, FromDocument: true, Replace: true, SplitLevel: 1})).must(t)
	if len(cards) != 1 || cards[0].Title != "ADR 1" {
		t.Fatalf("import %+v", cards)
	}
	v := of(c.GetSpec(ctx, none, "s")).must(t)
	if len(v.Docs) != 1 || v.Docs[0].Kind != "adr" || len(v.Trees) != 1 || v.Trees[0] != key {
		t.Fatalf("view docs %+v trees %+v", v.Docs, v.Trees)
	}
}
