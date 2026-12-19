package engine_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

func TestReindexLinksAndListsEdited(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		callerText := string(skillMD("caller", "Caller", "# Caller\n\nRun `/target`, then the `helper` skill and up:third.\n"))
		f, _ := fakeRepo(t, map[string][]entry{shaLinks: {
			e1("skills/a/caller/SKILL.md", callerText),
			e1("skills/a/caller/ref.txt", "reference\n"),
			{Path: "skills/b/target/SKILL.md", Content: skillMD("target", "Target", "# Target\n")},
			{Path: "skills/b/helper/SKILL.md", Content: skillMD("helper", "Helper", "# Helper\n")},
			{Path: "skills/c/third/SKILL.md", Content: skillMD("third", "Third", "# Third\n")},
			{Path: "skills/c/self/SKILL.md", Content: skillMD("self", "Self", "# Self\n\nSee `/self`.\n")},
		}})
		useGitHub(e, f)
		ps := picks("skills/a/caller", "skills/b/target", "skills/b/helper", "skills/c/third", "skills/c/self")
		ps[2].Name = "helper-x"
		must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repo, Version: "links", SHA: shaLinks, Category: "all", Skills: ps, Publish: true}))
		edit := func(name, tail string) string {
			text := string(must(e.DraftFile(ctx, w, name, "SKILL.md")).Content) + tail
			ok(t, e.EditImportedForTest(ctx, w, name, text))
			return text
		}
		callerEdited := edit("caller", "\nChanged here.\n")
		targetEdited := edit("target", "\nChanged target.\n")
		must(e.Publish(ctx, w, "target", skills.PublishInput{DraftRev: must(e.GetDraft(ctx, w, "target")).DraftRev}))
		edit("helper-x", "\nChanged helper.\n")
		mk(t, e, "helper-x-local", "all", "# Mine\n")
		ok(t, e.Store().Tx(ctx, func(tx *store.Tx) error {
			list, err := tx.SkillsBySourceRepo(ctx, tenantA, repo)
			if err != nil {
				return err
			}
			for _, s := range list {
				if err := tx.SetPublishedMentions(ctx, tenantA, s.ID, nil); err != nil {
					return err
				}
				cards, err := tx.ListCards(ctx, tenantA, s.ID)
				if err != nil {
					return err
				}
				for _, c := range cards {
					if err := tx.SetDraftMentions(ctx, tenantA, c.ID, nil); err != nil {
						return err
					}
				}
			}
			return nil
		}))
		if _, err := e.AdminReindex(ctx, w); !errors.Is(err, skills.ErrForbidden) {
			t.Fatalf("writer: %v", err)
		}
		got := must(e.AdminReindex(ctx, admin()))
		if got.Relinked != 5 || !slices.Equal(got.Edited, []string{"caller", "helper-x", "target"}) {
			t.Errorf("reindex = %+v", got)
		}
		for _, drafts := range []bool{true, false} {
			var edges []string
			for _, ed := range must(e.Graph(ctx, w, drafts)).Edges {
				edges = append(edges, ed.From+">"+ed.To)
			}
			slices.Sort(edges)
			if want := []string{"caller>helper-x", "caller>target", "caller>third"}; !slices.Equal(edges, want) {
				t.Errorf("drafts=%v edges = %v, want %v", drafts, edges, want)
			}
		}
		if !slices.Equal(got.Copies, []string{"caller-local", "target-local"}) || len(got.Problems) != 1 || !strings.Contains(got.Problems[0], "helper-x-local") {
			t.Errorf("copies %v, problems %v", got.Copies, got.Problems)
		}
		for _, c := range []struct {
			name, original, text string
			version              int
		}{{"caller-local", "caller", callerEdited, 0}, {"target-local", "target", targetEdited, 1}} {
			d := must(e.GetDraft(ctx, w, c.name))
			if d.Source != nil || d.Version != c.version || d.Category != "all" || d.Description != must(e.GetDraft(ctx, w, c.original)).Description {
				t.Errorf("%s: %+v", c.name, d.SkillSummary)
			}
			if got, want := string(must(e.DraftFile(ctx, w, c.name, "SKILL.md")).Content), strings.Replace(c.text, "name: "+c.original+"\n", "name: "+c.name+"\n", 1); got != want {
				t.Errorf("%s text = %q, want %q", c.name, got, want)
			}
		}
		if f := must(e.DraftFile(ctx, w, "caller-local", "ref.txt")); string(f.Content) != "reference\n" {
			t.Errorf("file = %q", f.Content)
		}
		if again := must(e.AdminReindex(ctx, admin())); len(again.Copies) != 0 || len(again.Problems) != 1 || len(must(e.Skills(ctx, w, skills.SkillFilter{Drafts: true}))) != 8 {
			t.Errorf("second run = %+v", again)
		}
	})
}
