package engine_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// uses is the text of a skill with one card that mentions target.
func uses(card, target string) string {
	return "# " + card + "\n\nUse [[skill:" + target + "]] first.\n"
}

func TestRenameShowsEverywhere(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		a := mk(t, e, "a", "git", "# A\n\nText of a.\n")
		b := mk(t, e, "b", "git", "# Steps\n\nUse [[skill:a]] first.\n\n```\n[[skill:a]]\n```\n")
		if got := b.Cards[0].Body; got != "Use [[skill:a]] first.\n\n```\n[[skill:a]]\n```" {
			t.Fatalf("body before: %q", got)
		}
		c := "c"
		_, err := e.UpdateSkill(t.Context(), writer(), "a", skills.SkillPatch{Rev: a.Rev, Name: &c})
		ok(t, err)

		got := must(e.GetDraft(t.Context(), writer(), "b"))
		if want := "Use [[skill:c]] first.\n\n```\n[[skill:a]]\n```"; got.Cards[0].Body != want {
			t.Errorf("body after = %q, want %q", got.Cards[0].Body, want)
		}
		if got.Cards[0].Rev != b.Cards[0].Rev || got.DraftRev != b.DraftRev {
			t.Errorf("revisions moved: card %d draft %d", got.Cards[0].Rev, got.DraftRev)
		}
		if len(got.Mentions) != 1 || got.Mentions[0] != "c" {
			t.Errorf("mentions = %v", got.Mentions)
		}
		var unknown *skills.UnknownSkillError
		if _, err := e.GetDraft(t.Context(), writer(), "a"); !errors.As(err, &unknown) || unknown.Name != "a" {
			t.Errorf("the old name: %v", err)
		}
		if err := func() error {
			_, err := e.UpdateSkill(t.Context(), writer(), "a", skills.SkillPatch{Rev: 2, Name: &c})
			return err
		}(); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("update by old name: %v", err)
		}
	})
}

func TestDeleteMentioned(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		a := mk(t, e, "git-workflow", "git", "# Git\n\nText.\n")
		del := func() error { return e.DeleteSkill(ctx, w, "git-workflow", a.Rev) }

		mk(t, e, "code-review", "git", uses("Before you start", "git-workflow"))
		wantText(t, del(), skills.ErrConflict, "git-workflow cannot be deleted: it is mentioned by code-review (card Before you start)")

		mk(t, e, "release", "git", uses("Before you start", "git-workflow"))
		ok(t, e.PublishForTest(ctx, w, "release", 4))
		wantText(t, del(), skills.ErrConflict,
			"git-workflow cannot be deleted: it is mentioned by code-review (card Before you start) and release (card Before you start, published version 4)")

		// Only the published version of release mentions it now.
		ok(t, e.FillDraftForTest(ctx, w, "release", "# Notes\n\nNothing.\n"))
		wantText(t, del(), skills.ErrConflict,
			"git-workflow cannot be deleted: it is mentioned by code-review (card Before you start) and release (published version 4)")

		mk(t, e, "docs", "git", uses("Steps", "git-workflow"))
		wantText(t, del(), skills.ErrConflict,
			"git-workflow cannot be deleted: it is mentioned by code-review (card Before you start), docs (card Steps) and release (published version 4)")

		var m *skills.MentionedError
		if err := del(); !errors.As(err, &m) || len(m.By) != 3 {
			t.Fatalf("typed error: %#v", err)
		}
	})
}

func TestDeleteSelfAndOldMentionsDoNotBlock(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		a := mk(t, e, "a", "git", uses("Steps", "a")) // mentions itself
		wantNoDelete := func(name string, rev int) {
			t.Helper()
			ok(t, e.DeleteSkill(ctx, w, name, rev))
		}
		// A mention only in an old version does not count either.
		x := mk(t, e, "x", "git", uses("Steps", "a"))
		ok(t, e.PublishForTest(ctx, w, "x", 1))
		ok(t, e.FillDraftForTest(ctx, w, "x", "# Steps\n\nNo mention.\n"))
		ok(t, e.PublishForTest(ctx, w, "x", 2))
		_ = x
		wantNoDelete("a", a.Rev)
		if list := must(e.Skills(ctx, w, skills.SkillFilter{Drafts: true})); len(list) != 1 || list[0].Name != "x" {
			t.Errorf("skills = %v", names(list))
		}
	})
}

func TestUnknownReferenceListsNames(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	mk(t, e, "code-review", "git", "# A\n")
	mk(t, e, "git-workflow", "git", "# A\n")
	mk(t, e, "release", "git", "# A\n")
	_, err := e.CreateSkill(t.Context(), writer(), skills.SkillInput{Name: "x", Description: "d", Category: "git", Markdown: uses("Steps", "git-workflw")})
	wantText(t, err, skills.ErrNotFound, `no skill is named "git-workflw"; valid names: code-review, git-workflow, release`)
	var u *skills.UnknownSkillError
	if !errors.As(err, &u) {
		t.Fatalf("typed: %#v", err)
	}
	// Nothing of x was stored.
	if list := must(e.Skills(t.Context(), writer(), skills.SkillFilter{Drafts: true})); len(list) != 3 {
		t.Errorf("skills = %v", names(list))
	}
	e2 := newEngine(t)
	must(e2.CreateCategory(t.Context(), writer(), "git"))
	_, err = e2.CreateSkill(t.Context(), writer(), skills.SkillInput{Name: "x", Description: "d", Category: "git", Markdown: uses("Steps", "y")})
	wantText(t, err, skills.ErrNotFound, `no skill is named "y"; there are no skills yet`)
}

func TestInvalidReferenceNames(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	must(e.CreateCategory(t.Context(), writer(), "git"))
	for _, tc := range []struct{ ref, text string }{
		{"[[skill:A b]]", `"[[skill:A b]]" is not a skill name: use lowercase letters, digits and single hyphens`},
		{"[[skill:@12]]", `"[[skill:@12]]" is not a skill name: use lowercase letters, digits and single hyphens`},
	} {
		_, err := e.CreateSkill(t.Context(), writer(), skills.SkillInput{Name: "x", Description: "d", Category: "git", Markdown: "# S\n\n" + tc.ref + "\n"})
		wantText(t, err, skills.ErrInvalid, tc.text)
	}
}

func TestCircleAllowed(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "a", "git", "# A\n")
		mk(t, e, "b", "git", uses("Steps", "a"))
		ok(t, e.FillDraftForTest(ctx, w, "a", uses("Steps", "b")))
		g := must(e.Graph(ctx, w, true))
		if len(g.Edges) != 2 || g.Edges[0] != (skills.GraphEdge{From: "a", To: "b"}) || g.Edges[1] != (skills.GraphEdge{From: "b", To: "a"}) {
			t.Errorf("edges = %v", g.Edges)
		}
		for _, n := range g.Nodes {
			if n.Degree != 2 {
				t.Errorf("degree of %s = %d", n.Name, n.Degree)
			}
		}
	})
}

func TestStaleSkillUpdate(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		a := mk(t, e, "release", "git", "# R\n")
		first, second := "First", "Second"
		d := must(e.UpdateSkill(ctx, w, "release", skills.SkillPatch{Rev: a.Rev, Description: &first}))
		if d.Rev != 2 || d.Description != "First" || d.DraftRev != a.DraftRev+1 {
			t.Fatalf("after the first: rev %d, %q, draft_rev %d", d.Rev, d.Description, d.DraftRev)
		}
		_, err := e.UpdateSkill(ctx, w, "release", skills.SkillPatch{Rev: a.Rev, Description: &second})
		wantText(t, err, skills.ErrConflict,
			`release changed since revision 1 (now 2), so nothing was saved. Now: name "release", category "git", trigger "", description "First"`)
		var stale *skills.StaleError
		if !errors.As(err, &stale) {
			t.Fatalf("typed: %#v", err)
		}
		if got := must(e.GetDraft(ctx, w, "release")); got.Description != "First" || got.Rev != 2 {
			t.Errorf("changed by the refused update: %+v", got.SkillSummary)
		}
		if !strings.Contains(must(e.GetDraft(ctx, w, "release")).Header, "description: First") {
			t.Errorf("header: %q", must(e.GetDraft(ctx, w, "release")).Header)
		}
	})
}

func TestNameInUse(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "release", "git", "")
	b := mk(t, e, "other", "git", "")
	_, err := e.CreateSkill(ctx, w, skills.SkillInput{Name: "release", Description: "d", Category: "git"})
	wantText(t, err, skills.ErrExists, `a skill named "release" already exists`)
	name := "release"
	_, err = e.UpdateSkill(ctx, w, "other", skills.SkillPatch{Rev: b.Rev, Name: &name})
	wantText(t, err, skills.ErrExists, `a skill named "release" already exists`)
}

func TestCategoryInUse(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "code-review", "git", "")
	mk(t, e, "release", "git", "")
	cat := must(e.Categories(ctx, w))
	if len(cat) != 1 || cat[0].Name != "git" || cat[0].Skills != 2 {
		t.Fatalf("categories = %+v", cat)
	}
	wantText(t, e.DeleteCategory(ctx, w, "git", cat[0].Rev), skills.ErrConflict, "git cannot be deleted: it holds code-review and release")
	mk(t, e, "tdd", "git", "")
	wantText(t, e.DeleteCategory(ctx, w, "git", cat[0].Rev), skills.ErrConflict, "git cannot be deleted: it holds code-review, release and tdd")
	// Stale revision first, then in use.
	_, err := e.UpdateCategory(ctx, w, "git", "vcs", 5)
	wantText(t, err, skills.ErrConflict, `git changed since revision 5 (now 1), so nothing was saved. Now: name "git"`)
	got := must(e.UpdateCategory(ctx, w, "git", "vcs", 1))
	if got.Name != "vcs" || got.Rev != 2 || got.Skills != 3 {
		t.Errorf("renamed: %+v", got)
	}
	if d := must(e.GetDraft(ctx, w, "release")); d.Category != "vcs" {
		t.Errorf("the skill's category = %q", d.Category)
	}
	empty := must(e.CreateCategory(ctx, w, "empty"))
	ok(t, e.DeleteCategory(ctx, w, "empty", empty.Rev))
	if _, err := e.CreateCategory(ctx, w, "vcs"); !errors.Is(err, skills.ErrExists) {
		t.Errorf("duplicate category: %v", err)
	}
	if _, err := e.CreateCategory(ctx, w, "Bad Name"); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("bad category name: %v", err)
	}
}

func TestMoveToCategoryIsLive(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	a := mk(t, e, "a", "git", "")
	ok(t, e.PublishForTest(ctx, w, "a", 1))
	ok2 := must(e.CreateCategory(ctx, w, "ops"))
	_ = ok2
	ops := "ops"
	d := must(e.UpdateSkill(ctx, w, "a", skills.SkillPatch{Rev: a.Rev, Category: &ops}))
	if d.Category != "ops" || d.Changed {
		t.Fatalf("draft: category %q changed %v", d.Category, d.Changed)
	}
	// No publish needed: a reader sees the new category and the skill is still published.
	list := must(e.Skills(ctx, reader(), skills.SkillFilter{Category: "ops"}))
	if len(list) != 1 || list[0].Name != "a" || list[0].Category != "ops" || list[0].Version != 1 {
		t.Fatalf("reader list = %+v", list)
	}
	if got := must(e.Skills(ctx, reader(), skills.SkillFilter{Category: "git"})); len(got) != 0 {
		t.Errorf("old category lists %v", names(got))
	}
}

func TestSearch(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "git-workflow", "git", "# Git\n\nBranching rules.\n")
	mk(t, e, "release", "git", uses("Steps", "git-workflow"))
	trig := "Use before tagging"
	r := must(e.GetDraft(ctx, w, "release"))
	must(e.UpdateSkill(ctx, w, "release", skills.SkillPatch{Rev: r.Rev, Trigger: &trig}))
	mk(t, e, "draft-only", "git", "# Secret\n\nNeedle in a draft.\n")
	for _, n := range []string{"git-workflow", "release"} {
		ok(t, e.PublishForTest(ctx, w, n, 1))
	}
	// A published text and a later draft.
	ok(t, e.FillDraftForTest(ctx, w, "git-workflow", "# Git\n\nNew needle.\n"))

	find := func(p skills.Principal, q string) []string {
		return names(must(e.SearchSkills(ctx, p, q, 0)))
	}
	eq := func(got []string, want ...string) {
		t.Helper()
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("got %v, want %v", got, want)
		}
	}
	eq(find(reader(), "GIT-WORK"), "git-workflow", "release") // the name, and release mentions `git-workflow`
	eq(find(reader(), "about release"), "release")            // the description, without case
	eq(find(reader(), "TAGGING"), "release")                  // the trigger line
	eq(find(reader(), "branching"), "git-workflow")           // the published text
	eq(find(reader(), "new needle"))                          // a draft, never
	eq(find(reader(), "needle"))                              // not a published skill
	eq(find(reader(), "@"))                                   // the stored form of a mention does not match
	eq(find(reader(), "[[skill"))
	eq(find(w, "draft-only"), "draft-only") // a writer finds the name of an unpublished skill
	eq(find(w, "needle"))                   // but not its draft text
}

func TestSearchLimitsAndRefusals(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	for i := range 130 {
		mk(t, e, fmt.Sprintf("skill-%03d", i), "git", "")
	}
	if got := must(e.SearchSkills(ctx, w, "skill", 0)); len(got) != 20 {
		t.Errorf("default limit gave %d", len(got))
	}
	if got := must(e.SearchSkills(ctx, w, "skill", 1000)); len(got) != 100 {
		t.Errorf("clamped limit gave %d", len(got))
	}
	if _, err := e.SearchSkills(ctx, w, "skill", -1); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("negative limit: %v", err)
	}
	if _, err := e.History(ctx, w, skills.HistoryFilter{Limit: -1}); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("negative history limit: %v", err)
	}
	if _, err := e.History(ctx, w, skills.HistoryFilter{After: -1}); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("negative after: %v", err)
	}
	if got := must(e.History(ctx, w, skills.HistoryFilter{})); len(got) != 100 {
		t.Errorf("history default gave %d", len(got))
	}
	// 130 skills, a category and 130 more skills with two updates each: 521 events.
	for i := range 130 {
		mk(t, e, fmt.Sprintf("more-%03d", i), "git", "")
	}
	for i := range 260 {
		trigger := fmt.Sprintf("trigger %d", i)
		name := fmt.Sprintf("skill-%03d", i%130)
		if i >= 130 {
			name = fmt.Sprintf("more-%03d", i%130)
		}
		d := must(e.GetDraft(ctx, w, name))
		must(e.UpdateSkill(ctx, w, name, skills.SkillPatch{Rev: d.Rev, Trigger: &trigger}))
	}
	if got := must(e.History(ctx, w, skills.HistoryFilter{Limit: 100000})); len(got) != 500 {
		t.Errorf("history clamp gave %d", len(got))
	}
}

func TestHistoryAndEvents(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx := t.Context()
	agent := writer()
	agent.Name, agent.Agent = "agents", "implementor"
	must(e.CreateCategory(ctx, agent, "git"))
	a := must(e.CreateSkill(ctx, agent, skills.SkillInput{Name: "a", Description: "d", Category: "git"}))
	n := "b"
	must(e.UpdateSkill(ctx, agent, "a", skills.SkillPatch{Rev: a.Rev, Name: &n}))
	ok(t, e.DeleteSkill(ctx, agent, "b", 2))
	var actions []string
	for _, ev := range must(e.History(ctx, writer(), skills.HistoryFilter{})) {
		actions = append(actions, ev.Action)
		if ev.Actor != "u-a" || ev.ActorName != "agents" || ev.Agent != "implementor" {
			t.Errorf("%s by %q %q %q", ev.Action, ev.Actor, ev.ActorName, ev.Agent)
		}
	}
	want := "skill_deleted,skill_renamed,skill_created,category_created" // newest first
	if strings.Join(actions, ",") != want {
		t.Errorf("actions = %v, want %s", actions, want)
	}
	var data struct{ Name, Category string }
	last := must(e.History(ctx, writer(), skills.HistoryFilter{}))
	ok(t, json.Unmarshal(last[0].Data, &data))
	if data.Name != "b" || data.Category != "git" {
		t.Errorf("skill_deleted data = %+v", data)
	}
	// Before pages back without gaps or repeats, After keeps the newer ones.
	if p := must(e.History(ctx, writer(), skills.HistoryFilter{Limit: 2})); len(p) != 2 || p[0].Seq != last[0].Seq {
		t.Errorf("first page = %+v", p)
	} else if q := must(e.History(ctx, writer(), skills.HistoryFilter{Limit: 2, Before: p[1].Seq})); len(q) != 2 || q[0].Seq != last[2].Seq || q[1].Seq != last[3].Seq {
		t.Errorf("page before = %+v", q)
	}
	if n := must(e.History(ctx, writer(), skills.HistoryFilter{After: last[2].Seq})); len(n) != 2 {
		t.Errorf("after = %+v", n)
	}
	if _, err := e.History(ctx, writer(), skills.HistoryFilter{After: 1, Before: 5}); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("after and before: %v", err)
	}
	if _, err := e.History(ctx, writer(), skills.HistoryFilter{Before: -1}); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("negative before: %v", err)
	}
	if _, err := e.History(ctx, writer(), skills.HistoryFilter{Skill: "nobody"}); !errors.Is(err, skills.ErrNotFound) {
		t.Errorf("history of an unknown skill: %v", err)
	}
}

func TestDeleteKeepsContent(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		a := mk(t, e, "a", "git", "# A\n\nText.\n\n## Sub\n\nMore.\n")
		ok(t, e.PutFileForTest(ctx, w, "a", "scripts/run.sh", []byte("echo\n")))
		ok(t, e.PublishForTest(ctx, w, "a", 1))
		before := countRows(t, e)
		ok(t, e.DeleteSkill(ctx, w, "a", a.Rev))

		after := countRows(t, e)
		for _, table := range []string{"cards", "draft_files", "blobs", "skill_versions", "version_files"} {
			if after[table] != before[table] || after[table] == 0 {
				t.Errorf("%s: %d rows before, %d after", table, before[table], after[table])
			}
		}
		if after["skills"] != 1 {
			t.Errorf("the row of the skill itself is kept: %d", after["skills"])
		}
		for _, drafts := range []bool{false, true} {
			if got := must(e.Skills(ctx, w, skills.SkillFilter{Drafts: drafts})); len(got) != 0 {
				t.Errorf("list (drafts %v) = %v", drafts, names(got))
			}
			if g := must(e.Graph(ctx, w, drafts)); len(g.Nodes) != 0 {
				t.Errorf("graph (drafts %v) = %+v", drafts, g)
			}
		}
		if got := must(e.SearchSkills(ctx, w, "a", 0)); len(got) != 0 {
			t.Errorf("search = %v", names(got))
		}
		if _, err := e.GetDraft(ctx, w, "a"); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("GetDraft: %v", err)
		}
		// The cards and the file cannot be reached through the store either.
		ok(t, e.Store().Read(ctx, func(tx *store.Tx) error {
			if cs, err := tx.ListCards(ctx, "a", 1); err != nil || len(cs) != 0 {
				t.Errorf("cards of a deleted skill: %v %v", cs, err)
			}
			if _, err := tx.GetCard(ctx, "a", 1); !errors.Is(err, skills.ErrNotFound) {
				t.Errorf("GetCard: %v", err)
			}
			if fs, err := tx.ListDraftFiles(ctx, "a", 1); err != nil || len(fs) != 0 {
				t.Errorf("files: %v %v", fs, err)
			}
			return nil
		}))
		// The name is free, and the event holds name and category.
		mk(t, e, "a", "git", "")
		var found bool
		for _, ev := range must(e.History(ctx, w, skills.HistoryFilter{})) {
			if ev.Action == "skill_deleted" {
				var d struct{ Name, Category string }
				ok(t, json.Unmarshal(ev.Data, &d))
				found = d.Name == "a" && d.Category == "git"
			}
		}
		if !found {
			t.Error("no skill_deleted event with name and category")
		}
	})
}

// countRows counts the rows of every table in a backup dump.
func countRows(t *testing.T, e *engine.Engine) map[string]int {
	t.Helper()
	out := map[string]int{}
	ok(t, e.Store().ExportBackup(t.Context(), func(table string, _ map[string]any) error {
		out[table]++
		return nil
	}))
	return out
}

func TestReusedNameIsADifferentSkill(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		old := mk(t, e, "a", "git", "# A\n")
		mk(t, e, "b", "git", uses("Steps", "a"))
		ok(t, e.PublishForTest(ctx, w, "b", 1))
		ok(t, e.FillDraftForTest(ctx, w, "b", "# Steps\n\nNo mention.\n"))
		ok(t, e.PublishForTest(ctx, w, "b", 2))
		ok(t, e.DeleteSkill(ctx, w, "a", old.Rev))
		fresh := mk(t, e, "a", "git", "# New a\n")

		bID := store1(t, e, "b")
		got := must(e.VersionEditingForTest(ctx, w, bID, 1))
		if !strings.Contains(got, "`a`") || strings.Contains(got, "[[skill:a]]") {
			t.Errorf("old version shows %q", got)
		}
		if len(fresh.MentionedBy) != 0 {
			t.Errorf("mentioned by %v", fresh.MentionedBy)
		}
		ok(t, e.DeleteSkill(ctx, w, "a", fresh.Rev))
	})
}

// store1 is the id of the live skill name.
func store1(t *testing.T, e *engine.Engine, name string) skills.SkillID {
	t.Helper()
	var id skills.SkillID
	ok(t, e.Store().Read(t.Context(), func(tx *store.Tx) error {
		s, err := tx.SkillByName(t.Context(), tenantA, name)
		id = s.ID
		return err
	}))
	return id
}

func TestTenantsAreIsolated(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		wa, wb := writer(), who(tenantB, "w")
		must(e.CreateCategory(ctx, wa, "git"))
		a := must(e.CreateSkill(ctx, wa, skills.SkillInput{Name: "secret", Description: "d", Category: "git", Markdown: "# S\n\nSecret text.\n"}))
		ok(t, e.PublishForTest(ctx, wa, "secret", 1))
		mk(t, e, "other", "git", uses("Steps", "secret"))

		if got := must(e.Skills(ctx, wb, skills.SkillFilter{Drafts: true})); len(got) != 0 {
			t.Errorf("list: %v", names(got))
		}
		if got := must(e.SearchSkills(ctx, wb, "secret", 0)); len(got) != 0 {
			t.Errorf("search: %v", names(got))
		}
		if c := must(e.Categories(ctx, wb)); len(c) != 0 {
			t.Errorf("categories: %v", c)
		}
		if _, err := e.GetDraft(ctx, wb, "secret"); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("draft: %v", err)
		}
		must(e.CreateCategory(ctx, wb, "mine-cat"))
		var u *skills.UnknownSkillError
		_, err := e.CreateSkill(ctx, wb, skills.SkillInput{Name: "mine", Description: "d", Category: "mine-cat", Markdown: uses("Steps", "secret")})
		if !errors.As(err, &u) || u.Name != "secret" || len(u.Valid) != 0 {
			t.Errorf("reference across tenants: %#v", err)
		}
		if g := must(e.Graph(ctx, wb, true)); len(g.Nodes) != 0 || len(g.Edges) != 0 {
			t.Errorf("graph: %+v", g)
		}
		for _, ev := range must(e.History(ctx, wb, skills.HistoryFilter{})) {
			if ev.Skill != "" {
				t.Errorf("history shows %+v", ev)
			}
		}
		if err := e.DeleteSkill(ctx, wb, "secret", a.Rev); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("delete: %v", err)
		}
		if err := e.DeleteCategory(ctx, wb, "git", 1); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("delete category: %v", err)
		}
		// The same name in tenant b is a different skill.
		must(e.CreateSkill(ctx, wb, skills.SkillInput{Name: "secret", Description: "mine", Category: "mine-cat"}))
		if got := must(e.GetDraft(ctx, wa, "secret")); got.Description != "About other" && got.Description != "d" {
			t.Errorf("tenant a's skill changed: %q", got.Description)
		}
	})
}

func TestStoredFormKeepsCodeAndEscapes(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	mk(t, e, "a", "git", "")
	id := store1(t, e, "a")
	text := "see [[skill:a]], `[[skill:a]]` and \\[[skill:a]]\n\n```\n[[skill:a]]\n```"
	got, ids, err := e.ToStoredForTest(t.Context(), writer(), text)
	ok(t, err)
	want := fmt.Sprintf("see [[skill:@%d]], `[[skill:a]]` and \\[[skill:a]]\n\n```\n[[skill:a]]\n```", id)
	if got != want || len(ids) != 1 || ids[0] != id {
		t.Errorf("stored %q %v, want %q", got, ids, want)
	}
	if _, _, err := e.ToStoredForTest(t.Context(), writer(), "[[skill:@1]]"); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("the stored form written by hand: %v", err)
	}
}

// TestHistoryPollsForwardWithoutGaps: 120 events above a seq, polled 50 at a
// time with after, arrive oldest first with no gap.
func TestHistoryPollsForwardWithoutGaps(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		must(e.CreateCategory(ctx, w, "git"))
		start := must(e.History(ctx, w, skills.HistoryFilter{Limit: 1}))[0].Seq
		for i := range 120 {
			mk(t, e, fmt.Sprintf("p-%03d", i), "git", "")
		}
		var got []string
		after := start
		for range 3 {
			page := must(e.History(ctx, w, skills.HistoryFilter{After: after, Limit: 50}))
			for i, ev := range page {
				if i > 0 && ev.Seq <= page[i-1].Seq {
					t.Fatalf("not ascending: %d after %d", ev.Seq, page[i-1].Seq)
				}
				got = append(got, ev.Skill)
			}
			if len(page) > 0 {
				after = page[len(page)-1].Seq
			}
		}
		if len(got) != 120 {
			t.Fatalf("got %d events, want 120", len(got))
		}
		for i, n := range got {
			if want := fmt.Sprintf("p-%03d", i); n != want {
				t.Fatalf("event %d is %s, want %s", i, n, want)
			}
		}
	})
}
