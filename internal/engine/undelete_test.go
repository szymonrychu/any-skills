package engine_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

func TestUndelete(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w, adm := t.Context(), writer(), admin()
		mk(t, e, "a", "git", "# A\n\nText of a.\n\n## Sub\n\nMore.\n")
		// x mentions a in its version 1 only: a can go, and x v1 shows it again later.
		mk(t, e, "x", "git", uses("Steps", "a"))
		ok(t, e.PublishForTest(ctx, w, "x", 1))
		ok(t, e.FillDraftForTest(ctx, w, "x", "# Steps\n\nNothing.\n"))
		ok(t, e.PublishForTest(ctx, w, "x", 2))
		ok(t, e.PutFileForTest(ctx, w, "a", "scripts/run.sh", []byte{0, 1, 2, '\r', '\n'}))
		ok(t, e.PublishForTest(ctx, w, "a", 1))
		ok(t, e.FillDraftForTest(ctx, w, "a", "# A\n\nDraft text, unpublished.\n"))
		before := must(e.GetDraft(ctx, w, "a"))
		aID := store1(t, e, "a")
		xID := store1(t, e, "x")
		if v := must(e.VersionEditingForTest(ctx, w, xID, 1)); v != "# Steps\n\nUse [[skill:a]] first.\n" {
			t.Fatalf("version 1 of x before: %q", v)
		}

		ok(t, e.DeleteSkill(ctx, w, "a", before.Rev))
		if v := must(e.VersionEditingForTest(ctx, w, xID, 1)); v != "# Steps\n\nUse `a` first.\n" {
			t.Fatalf("version 1 of x while a is deleted: %q", v)
		}
		deleted := must(e.DeletedSkills(ctx, adm))
		if len(deleted) != 1 || deleted[0].ID != aID || deleted[0].Name != "a" || deleted[0].Category != "git" || deleted[0].Version != 1 || deleted[0].By != "u-a" {
			t.Fatalf("deleted = %+v", deleted)
		}

		after := must(e.UndeleteSkill(ctx, adm, aID, skills.UndeleteInput{}))
		if got := store1(t, e, "a"); got != aID {
			t.Errorf("id %d, was %d", got, aID)
		}
		if after.Name != "a" || after.Category != "git" || after.Version != 1 || after.Changed != before.Changed || after.Header != before.Header {
			t.Errorf("after = %+v", after.SkillSummary)
		}
		if after.Rev != before.Rev+1 || after.DraftRev != before.DraftRev {
			t.Errorf("rev %d (was %d), draft_rev %d (was %d)", after.Rev, before.Rev, after.DraftRev, before.DraftRev)
		}
		if !slices.EqualFunc(after.Cards, before.Cards, func(x, y skills.Card) bool {
			return x.ID == y.ID && x.Rev == y.Rev && x.Title == y.Title && x.Body == y.Body && x.Parent == y.Parent && x.Position == y.Position
		}) || len(after.Files) != 1 || after.Files[0] != before.Files[0] {
			t.Errorf("draft differs:\nbefore %+v\nafter  %+v", before, after)
		}
		ok(t, e.Store().Read(ctx, func(tx *store.Tx) error {
			f := after.Files[0]
			b, err := tx.GetBlob(ctx, tenantA, f.SHA256)
			if err != nil || string(b) != "\x00\x01\x02\r\n" {
				t.Errorf("file bytes %q (%v)", b, err)
			}
			return nil
		}))
		list := must(e.Skills(ctx, reader(), skills.SkillFilter{}))
		if got := names(list); !slices.Equal(got, []string{"a", "x"}) || list[0].Version != 1 || list[0].Description != "About a" {
			t.Errorf("a reader sees %v %+v", got, list)
		}
		if v := must(e.VersionEditingForTest(ctx, w, xID, 1)); v != "# Steps\n\nUse [[skill:a]] first.\n" {
			t.Errorf("version 1 of x after: %q", v)
		}
		if got := must(e.DeletedSkills(ctx, adm)); len(got) != 0 {
			t.Errorf("still deleted: %+v", got)
		}
		var ev *skills.Event
		for _, h := range must(e.History(ctx, w, skills.HistoryFilter{})) {
			if h.Action == "skill_undeleted" {
				ev = &h
			}
		}
		var data struct{ Name, Category string }
		if ev == nil || ev.Actor != "root" || ev.ActorName != "root" || ev.Skill != "a" || json.Unmarshal(ev.Data, &data) != nil || data.Name != "a" || data.Category != "git" {
			t.Errorf("event = %+v", ev)
		}
	})
}

func TestUndeleteNameTaken(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w, adm := t.Context(), writer(), admin()
		a := mk(t, e, "release", "git", "# R\n")
		ok(t, e.DeleteSkill(ctx, w, "release", a.Rev))
		id := idOf(t, e, "release")
		mk(t, e, "release", "git", "# New\n")

		_, err := e.UndeleteSkill(ctx, adm, id, skills.UndeleteInput{})
		wantText(t, err, skills.ErrExists, `release cannot be brought back: a skill named "release" exists; give another name`)

		d := must(e.UndeleteSkill(ctx, adm, id, skills.UndeleteInput{Name: "release-old"}))
		if d.Name != "release-old" || !strings.Contains(d.Header, "name: release-old") {
			t.Errorf("name %q header %q", d.Name, d.Header)
		}
		// The name given is taken too.
		b := mk(t, e, "other", "git", "")
		ok(t, e.DeleteSkill(ctx, w, "other", b.Rev))
		_, err = e.UndeleteSkill(ctx, adm, idOf(t, e, "other"), skills.UndeleteInput{Name: "release"})
		wantText(t, err, skills.ErrExists, `other cannot be brought back: a skill named "release" exists; give another name`)
	})
}

func TestUndeleteSourceTaken(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w, adm := t.Context(), writer(), admin()
		a := mk(t, e, "tdd", "git", "# T\n")
		ok(t, e.SetSourceForTest(ctx, w, "tdd", "owner/repo", "skills/tdd"))
		ok(t, e.DeleteSkill(ctx, w, "tdd", a.Rev+0))
		mk(t, e, "tdd-2", "git", "")
		ok(t, e.SetSourceForTest(ctx, w, "tdd-2", "owner/repo", "skills/tdd"))

		_, err := e.UndeleteSkill(ctx, adm, idOf(t, e, "tdd"), skills.UndeleteInput{})
		wantText(t, err, skills.ErrExists, "tdd cannot be brought back: its source owner/repo skills/tdd now belongs to the skill tdd-2")
		// Under another name the source is still taken.
		_, err = e.UndeleteSkill(ctx, adm, idOf(t, e, "tdd"), skills.UndeleteInput{Name: "tdd-3"})
		wantText(t, err, skills.ErrExists, "tdd cannot be brought back: its source owner/repo skills/tdd now belongs to the skill tdd-2")
	})
}

func TestUndeleteCategoryGone(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w, adm := t.Context(), writer(), admin()
		a := mk(t, e, "a", "git", "")
		ok(t, e.DeleteSkill(ctx, w, "a", a.Rev))
		cats := must(e.Categories(ctx, w))
		ok(t, e.DeleteCategory(ctx, w, "git", cats[0].Rev))
		id := idOf(t, e, "a")

		d := must(e.UndeleteSkill(ctx, adm, id, skills.UndeleteInput{}))
		if d.Category != "git" {
			t.Errorf("category = %q", d.Category)
		}
		if got := must(e.Categories(ctx, w)); len(got) != 1 || got[0].Name != "git" || got[0].Skills != 1 {
			t.Errorf("categories = %+v", got)
		}

		b := mk(t, e, "b", "git", "")
		ok(t, e.DeleteSkill(ctx, w, "b", b.Rev))
		d = must(e.UndeleteSkill(ctx, adm, idOf(t, e, "b"), skills.UndeleteInput{Category: "ops"}))
		if d.Category != "ops" {
			t.Errorf("a given category wins: %q", d.Category)
		}
	})
}

func TestUndeleteNeverPublished(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w, adm := t.Context(), writer(), admin()
		a := mk(t, e, "a", "git", "# A\n\nDraft only.\n")
		ok(t, e.DeleteSkill(ctx, w, "a", a.Rev))
		d := must(e.UndeleteSkill(ctx, adm, idOf(t, e, "a"), skills.UndeleteInput{}))
		if d.Version != 0 || len(d.Cards) != 1 || d.Cards[0].Body != "Draft only." {
			t.Errorf("draft = %+v", d)
		}
		if got := must(e.Skills(ctx, reader(), skills.SkillFilter{})); len(got) != 0 {
			t.Errorf("a reader sees %v", names(got))
		}
		if got := must(e.Skills(ctx, w, skills.SkillFilter{Drafts: true})); len(got) != 1 {
			t.Errorf("a writer sees %v", names(got))
		}
	})
}

func TestUndeleteMentionOfDeleted(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w, adm := t.Context(), writer(), admin()
		mk(t, e, "c", "git", "")
		mk(t, e, "d", "git", "")
		b := mk(t, e, "b", "git", "# Steps\n\nUse [[skill:c]] and [[skill:d]].\n")
		ok(t, e.DeleteSkill(ctx, w, "b", b.Rev))
		// b is gone, so nothing holds c: it can go too, and a new c is another skill.
		c := must(e.GetDraft(ctx, w, "c"))
		ok(t, e.DeleteSkill(ctx, w, "c", c.Rev))
		mk(t, e, "c", "git", "")

		d := must(e.UndeleteSkill(ctx, adm, idOf(t, e, "b"), skills.UndeleteInput{}))
		if want := "Use `c` and [[skill:d]]."; d.Cards[0].Body != want {
			t.Errorf("body = %q, want %q", d.Cards[0].Body, want)
		}
		if d.Cards[0].Rev != b.Cards[0].Rev+1 || d.Cards[0].ID != b.Cards[0].ID || d.DraftRev != b.DraftRev+1 {
			t.Errorf("card rev %d id %d, draft_rev %d", d.Cards[0].Rev, d.Cards[0].ID, d.DraftRev)
		}
		if !slices.Equal(d.Mentions, []string{"d"}) {
			t.Errorf("mentions = %v", d.Mentions)
		}
		g := must(e.Graph(ctx, w, true))
		if len(g.Edges) != 1 || g.Edges[0] != (skills.GraphEdge{From: "b", To: "d"}) {
			t.Errorf("edges = %v", g.Edges)
		}
		dd := must(e.GetDraft(ctx, w, "d"))
		wantText(t, e.DeleteSkill(ctx, w, "d", dd.Rev), skills.ErrConflict, "d cannot be deleted: it is mentioned by b (card Steps)")
		// The new c is not mentioned by anything.
		if nc := must(e.GetDraft(ctx, w, "c")); len(nc.MentionedBy) != 0 {
			t.Errorf("new c is mentioned by %v", nc.MentionedBy)
		}
	})
}

func TestUndeleteRestoresPublishedMentions(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w, adm := t.Context(), writer(), admin()
		mk(t, e, "d", "git", "")
		b := mk(t, e, "b", "git", uses("Steps", "d"))
		ok(t, e.PublishForTest(ctx, w, "b", 3))
		ok(t, e.DeleteSkill(ctx, w, "b", b.Rev))
		must(e.UndeleteSkill(ctx, adm, idOf(t, e, "b"), skills.UndeleteInput{}))
		dd := must(e.GetDraft(ctx, w, "d"))
		wantText(t, e.DeleteSkill(ctx, w, "d", dd.Rev), skills.ErrConflict, "d cannot be deleted: it is mentioned by b (card Steps, published version 3)")
		if g := must(e.Graph(ctx, reader(), false)); len(g.Edges) != 0 {
			// d has no published version, so the edge is not in the published graph.
			t.Errorf("published edges = %v", g.Edges)
		}
	})
}

func TestDeletedAreTenantOnly(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		a := mk(t, e, "a", "git", "")
		ok(t, e.DeleteSkill(ctx, w, "a", a.Rev))
		id := idOf(t, e, "a")
		other := skills.Principal{Subject: "root", TenantID: tenantB, Groups: []string{"adm"}, Admin: true}
		if got := must(e.DeletedSkills(ctx, other)); len(got) != 0 {
			t.Errorf("another tenant sees %+v", got)
		}
		_, err := e.UndeleteSkill(ctx, other, id, skills.UndeleteInput{})
		if !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("another tenant brings it back: %v", err)
		}
		if got := must(e.DeletedSkills(ctx, admin())); len(got) != 1 {
			t.Errorf("the owner's tenant lost it: %+v", got)
		}
		// A live skill is not a deleted one.
		live := mk(t, e, "live", "git", "")
		_ = live
		_, err = e.UndeleteSkill(ctx, admin(), store1(t, e, "live"), skills.UndeleteInput{})
		if !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("undelete of a live skill: %v", err)
		}
	})
}

func TestUndeleteIsAdminOnly(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	a := mk(t, e, "a", "git", "")
	ok(t, e.DeleteSkill(ctx, w, "a", a.Rev))
	id := idOf(t, e, "a")
	const text = "only an admin can bring back a deleted skill"
	for name, p := range map[string]skills.Principal{"writer": w, "reader": reader(), "stranger": who(tenantA, "x")} {
		_, err := e.UndeleteSkill(ctx, p, id, skills.UndeleteInput{})
		if txt := refusal(t, err, skills.ErrForbidden); txt != text {
			t.Errorf("%s: %q", name, txt)
		}
		_, err = e.DeletedSkills(ctx, p)
		if txt := refusal(t, err, skills.ErrForbidden); txt != "only an admin can see deleted skills" {
			t.Errorf("%s list: %q", name, txt)
		}
	}
	if got := must(e.DeletedSkills(ctx, admin())); len(got) != 1 {
		t.Fatalf("deleted = %+v", got)
	}
}

func TestAgentLoginsAreRefusedEvenAsAdmin(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	a := mk(t, e, "a", "git", "")
	ok(t, e.DeleteSkill(ctx, w, "a", a.Rev))
	id := idOf(t, e, "a")
	agent := admin()
	agent.AgentClient = true
	_, err := e.UndeleteSkill(ctx, agent, id, skills.UndeleteInput{})
	wantText(t, err, skills.ErrForbidden, "only an admin can bring back a deleted skill")
	_, err = e.DeletedSkills(ctx, agent)
	wantText(t, err, skills.ErrForbidden, "only an admin can see deleted skills")
	if got := must(e.DeletedSkills(ctx, admin())); len(got) != 1 {
		t.Errorf("deleted = %+v", got)
	}
}

func TestUndeleteRebuildsAMentionInAHeading(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "c", "git", "")
		mk(t, e, "d", "git", "")
		b := mk(t, e, "b", "git", "# Use [[skill:c]] and [[skill:d]]\n\nText.\n")
		ok(t, e.DeleteSkill(ctx, w, "b", b.Rev))
		c := must(e.GetDraft(ctx, w, "c"))
		ok(t, e.DeleteSkill(ctx, w, "c", c.Rev))
		must(e.UndeleteSkill(ctx, admin(), idOf(t, e, "b"), skills.UndeleteInput{}))
		ok(t, e.PublishForTest(ctx, w, "b", 1))
		// The heading of the published text names the deleted skill, not its id.
		xID := store1(t, e, "b")
		got := must(e.VersionEditingForTest(ctx, w, xID, 1))
		if got != "# Use `c` and [[skill:d]]\n\nText.\n" {
			t.Errorf("published text = %q", got)
		}
		dd := must(e.GetDraft(ctx, w, "d"))
		wantText(t, e.DeleteSkill(ctx, w, "d", dd.Rev), skills.ErrConflict, "d cannot be deleted: it is mentioned by b (card Use `c` and [[skill:d]], published version 1)")
	})
}
