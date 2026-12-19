package engine_test

import (
	"errors"
	"slices"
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
			{Path: "skills/b/target/SKILL.md", Content: skillMD("target", "Target", "# Target\n")},
			{Path: "skills/b/helper/SKILL.md", Content: skillMD("helper", "Helper", "# Helper\n")},
			{Path: "skills/c/third/SKILL.md", Content: skillMD("third", "Third", "# Third\n")},
			{Path: "skills/c/self/SKILL.md", Content: skillMD("self", "Self", "# Self\n\nSee `/self`.\n")},
		}})
		useGitHub(e, f)
		ps := picks("skills/a/caller", "skills/b/target", "skills/b/helper", "skills/c/third", "skills/c/self")
		ps[2].Name = "helper-x"
		must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repo, Version: "links", SHA: shaLinks, Category: "all", Skills: ps, Publish: true}))
		ok(t, e.EditImportedForTest(ctx, w, "caller", string(must(e.DraftFile(ctx, w, "caller", "SKILL.md")).Content)+"\nChanged here.\n"))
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
		if got.Relinked != 5 || !slices.Equal(got.Edited, []string{"caller"}) {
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
	})
}
