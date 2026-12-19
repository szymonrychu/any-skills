package engine_test

import (
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func TestImportedSkillIsReadOnly(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w, adm := t.Context(), writer(), admin()
		importAs(t, e, "a", "git", "owner/repo", "skills/a", "# A\n\n## Steps\n\nDo.\n")
		d := must(e.GetDraft(ctx, w, "a"))
		if len(d.Cards) == 0 {
			t.Fatal("no card")
		}
		c, text := d.Cards[0], string(must(e.DraftFile(ctx, w, "a", "SKILL.md")).Content)
		name := "b"
		title := "T"
		two := 2
		rows := []struct {
			name string
			call func() error
		}{
			{"UpdateSkill", func() error {
				_, err := e.UpdateSkill(ctx, w, "a", skills.SkillPatch{Rev: d.Rev, Name: &name})
				return err
			}},
			{"DeleteSkill", func() error { return e.DeleteSkill(ctx, w, "a", d.Rev) }},
			{"PutSkill", func() error {
				_, err := e.PutSkill(ctx, w, skills.PutInput{SkillInput: skills.SkillInput{Name: "a", Description: "d", Category: "git", Markdown: "# A\n"}, DraftRev: d.DraftRev})
				return err
			}},
			{"PutFile", func() error {
				_, err := e.PutFile(ctx, w, "a", skills.FileInput{Path: "n.txt", Content: []byte("x"), DraftRev: d.DraftRev})
				return err
			}},
			{"DeleteFile", func() error { _, err := e.DeleteFile(ctx, w, "a", "n.txt", d.DraftRev); return err }},
			{"ImportOutline", func() error { _, err := e.ImportOutline(ctx, w, "a", "SKILL.md", text, d.DraftRev); return err }},
			{"Restore", func() error { _, err := e.Restore(ctx, w, "a", 1, d.DraftRev); return err }},
			{"AddCard", func() error { _, err := e.AddCard(ctx, w, "a", skills.CardInput{Title: "T", Body: "b"}); return err }},
			{"AddCardTree", func() error {
				_, err := e.AddCardTree(ctx, w, "a", 0, []skills.CardNode{{Title: "T", Body: "b"}})
				return err
			}},
			{"UpdateCard", func() error {
				_, err := e.UpdateCard(ctx, w, c.ID, skills.CardPatch{Rev: c.Rev, Title: &title})
				return err
			}},
			{"MoveCard", func() error {
				_, err := e.MoveCard(ctx, w, c.ID, skills.CardMove{Rev: c.Rev, Parent: c.ID, Position: &two})
				return err
			}},
			{"SplitCard", func() error { _, err := e.SplitCard(ctx, w, c.ID, c.Rev, 1, "T"); return err }},
			{"JoinCard", func() error { _, err := e.JoinCard(ctx, w, c.ID, c.Rev); return err }},
			{"ExplodeCard", func() error { _, err := e.ExplodeCard(ctx, w, c.ID, c.Rev); return err }},
			{"DeleteCard", func() error { return e.DeleteCard(ctx, w, c.ID, c.Rev) }},
		}
		for _, r := range rows {
			wantText(t, r.call(), skills.ErrConflict, "a is imported from owner/repo at main; it changes only by importing again")
			if got := must(e.GetDraft(ctx, w, "a")); got.DraftRev != d.DraftRev || got.Rev != d.Rev {
				t.Fatalf("%s changed the draft: %d/%d, was %d/%d", r.name, got.Rev, got.DraftRev, d.Rev, d.DraftRev)
			}
		}
		publish(t, e, w, "a", 1)
		ok(t, e.DeleteSkill(ctx, adm, "a", must(e.GetDraft(ctx, w, "a")).Rev))
	})
}
