package engine_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// TestReaderSeesNoDraftOnlySkill: a skill without a published version shows up
// nowhere a reader looks: history (events, the filter, the unknown-name text),
// graph, lists, search, the category counts.
func TestReaderSeesNoDraftOnlySkill(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w, r := t.Context(), writer(), reader()
		mk(t, e, "public", "git", "# P\n\nText.\n")
		publish(t, e, w, "public", 1)
		mk(t, e, "secret-draft", "git", uses("Steps", "public"))
		mk(t, e, "other-secret", "ops", "")

		for _, ev := range must(e.History(ctx, r, skills.HistoryFilter{})) {
			if ev.Skill == "secret-draft" || ev.Skill == "other-secret" {
				t.Errorf("history shows %+v", ev)
			}
		}
		if got := must(e.History(ctx, w, skills.HistoryFilter{Skill: "secret-draft"})); len(got) == 0 {
			t.Error("a writer sees no events of the draft")
		}
		_, err := e.History(ctx, r, skills.HistoryFilter{Skill: "secret-draft"})
		wantText(t, err, skills.ErrNotFound, `no skill is named "secret-draft"; valid names: public`)
		if g := must(e.Graph(ctx, r, false)); len(g.Nodes) != 1 || len(g.Edges) != 0 {
			t.Errorf("graph = %+v", g)
		}
		if got := names(must(e.Skills(ctx, r, skills.SkillFilter{}))); !slices.Equal(got, []string{"public"}) {
			t.Errorf("list = %v", got)
		}
		if got := names(must(e.SearchSkills(ctx, r, "secret", 0))); len(got) != 0 {
			t.Errorf("search = %v", got)
		}
		counts := map[string]int{}
		for _, c := range must(e.Categories(ctx, r)) {
			counts[c.Name] = c.Skills
		}
		if counts["git"] != 1 || counts["ops"] != 0 {
			t.Errorf("a reader's counts = %v", counts)
		}
		// Paging past a long run of hidden events still fills the page.
		for i := range 20 {
			d := must(e.GetDraft(ctx, w, "secret-draft"))
			trig := fmt.Sprint("t", i)
			must(e.UpdateSkill(ctx, w, "secret-draft", skills.SkillPatch{Rev: d.Rev, Trigger: &trig}))
		}
		if got := must(e.History(ctx, r, skills.HistoryFilter{Limit: 2})); len(got) != 2 {
			t.Errorf("page = %+v", got)
		}
	})
}

func TestReaderHistoryMatchesByID(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w, r := t.Context(), writer(), reader()
		old := mk(t, e, "x", "git", "")
		ok(t, e.DeleteSkill(ctx, w, "x", old.Rev))
		mk(t, e, "x", "git", "")
		publish(t, e, w, "x", 1)
		var got []string
		for _, ev := range must(e.History(ctx, r, skills.HistoryFilter{})) {
			if ev.Skill != "" {
				got = append(got, ev.Action)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, []string{"published", "skill_created"}) {
			t.Errorf("a reader sees %v of x, want only the new one's skill_created and published", got)
		}
	})
}

func TestUnknownCategoryIsRefused(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	in := skills.SkillInput{Name: "a", Description: "d", Category: "gitt"}
	_, err := e.CreateSkill(ctx, w, in)
	wantText(t, err, skills.ErrNotFound, `no category is named "gitt"; there are no categories yet; create one with category_create`)
	must(e.CreateCategory(ctx, w, "ops"))
	must(e.CreateCategory(ctx, w, "git"))
	_, err = e.CreateSkill(ctx, w, in)
	wantText(t, err, skills.ErrNotFound, `no category is named "gitt"; valid names: git, ops`)
	in.Category = "git"
	d := must(e.CreateSkill(ctx, w, in))
	other := "gitt"
	_, err = e.UpdateSkill(ctx, w, "a", skills.SkillPatch{Rev: d.Rev, Category: &other})
	wantText(t, err, skills.ErrNotFound, `no category is named "gitt"; valid names: git, ops`)
}

func TestRenameCategoryToItselfChangesNothing(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	c := must(e.CreateCategory(ctx, w, "git"))
	before := len(must(e.History(ctx, w, skills.HistoryFilter{})))
	got := must(e.UpdateCategory(ctx, w, "git", "git", c.Rev))
	if got.Rev != c.Rev || len(must(e.History(ctx, w, skills.HistoryFilter{}))) != before {
		t.Errorf("rev %d (was %d), events changed", got.Rev, c.Rev)
	}
}

func TestCardDepthStartsAtOne(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	d := mk(t, e, "a", "git", "# Root\n\n## Child\n\ntext\n\n### Grand\n\ntext\n")
	var depths []int
	for _, c := range d.Cards {
		depths = append(depths, c.Depth)
	}
	if !slices.Equal(depths, []int{1, 2, 3}) {
		t.Errorf("depths = %v", depths)
	}
}

// BenchmarkSearchWithLimit: 500 published skills match by name and the limit is
// 5; the work does not grow with the 500.
func BenchmarkSearchWithLimit(b *testing.B) {
	e := newEngine(b)
	ctx, w := b.Context(), writer()
	if _, err := e.CreateCategory(ctx, w, "git"); err != nil {
		b.Fatal(err)
	}
	for i := range 500 {
		name := fmt.Sprintf("skill-%03d", i)
		if _, err := e.CreateSkill(ctx, w, skills.SkillInput{Name: name, Description: "d", Category: "git"}); err != nil {
			b.Fatal(err)
		}
		if _, err := e.Publish(ctx, w, name, skills.PublishInput{DraftRev: 1}); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for range b.N {
		got, err := e.SearchSkills(ctx, reader(), "skill", 5)
		if err != nil || len(got) != 5 {
			b.Fatal(len(got), err)
		}
	}
}

// TestReaderHistoryIsBounded: the queries of a reader's History page do not
// grow with the number of published skills.
func TestReaderHistoryIsBounded(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	must(e.CreateCategory(ctx, w, "git"))
	for i := range 600 {
		name := fmt.Sprintf("skill-%03d", i)
		must(e.CreateSkill(ctx, w, skills.SkillInput{Name: name, Description: "d", Category: "git"}))
		publish(t, e, w, name, 1)
	}
	before := e.Store().QueryCount()
	got := must(e.History(ctx, reader(), skills.HistoryFilter{Limit: 50}))
	if used := e.Store().QueryCount() - before; len(got) != 50 || used > 5 {
		t.Errorf("%d events took %d queries", len(got), used)
	}
}
