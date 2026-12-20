package storetest

import (
	"context"
	"errors"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// Binary is the content Fill stores: a NUL, high bytes and a CRLF.
var Binary = []byte{0, 1, 2, 0xff, '\r', '\n'}

// Filled names what Fill made.
type Filled struct {
	Git, Ops            int64
	Release, Tdd, Gone  store.Skill
	ReleaseCards, Gone_ []skills.CardID
	Sha                 string
}

// Fill writes a row of every table for the tenant through the store, with NULLs
// and values in every nullable column, CRLF and binary content, a published
// skill with a source, a manual-only skill with an agent in its version, and a
// deleted skill with its cards and its skill_deleted event.
func Fill(t *testing.T, s *store.Store, tenant skills.TenantID) Filled {
	t.Helper()
	var f Filled
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		git, err := tx.InsertCategory(ctx, tenant, "git")
		if err != nil {
			return err
		}
		ops, err := tx.InsertCategory(ctx, tenant, "ops")
		if err != nil {
			return err
		}
		f.Git, f.Ops = git.ID, ops.ID
		src := &store.SkillSource{Repo: "owner/repo", Path: "skills/release", Version: "v1", SHA: "abc", Digest: "dig"}
		if f.Release, err = tx.InsertSkill(ctx, tenant, store.Skill{Name: "release", CategoryID: git.ID, Description: "Cuts a release",
			Header: "---\r\nname: release\r\n---\r\n", CreatedBy: "alice", Source: src}); err != nil {
			return err
		}
		if f.Tdd, err = tx.InsertSkill(ctx, tenant, store.Skill{Name: "tdd", CategoryID: ops.ID, Description: "Test first", ManualOnly: true, CreatedBy: "alice"}); err != nil {
			return err
		}
		if f.Gone, err = tx.InsertSkill(ctx, tenant, store.Skill{Name: "gone", CategoryID: git.ID, Description: "Will go", CreatedBy: "alice"}); err != nil {
			return err
		}
		if f.ReleaseCards, err = tx.ReplaceCards(ctx, tenant, f.Release.ID, []store.CardWrite{
			{Card: store.Card{Title: "Release", Body: "text", NoHeading: true}},
			{Card: store.Card{Title: "Steps", Body: "a\r\nb", Heading: ptr("## Steps  "), Lead: ptr("\r\n\r\n"), Tail: ptr("\r\n")}, Under: 1},
		}); err != nil {
			return err
		}
		if f.Gone_, err = tx.ReplaceCards(ctx, tenant, f.Gone.ID, []store.CardWrite{{Card: store.Card{Title: "Deleted skill card"}}}); err != nil {
			return err
		}
		if err := tx.SetDraftMentions(ctx, tenant, f.ReleaseCards[1], []skills.SkillID{f.Tdd.ID}); err != nil {
			return err
		}
		sha, size, err := tx.PutBlob(ctx, tenant, Binary)
		if err != nil {
			return err
		}
		f.Sha = sha
		if size != int64(len(Binary)) {
			t.Errorf("PutBlob size %d", size)
		}
		file := store.FileRef{Path: "scripts/run.sh", SHA256: sha, Executable: true}
		if err := tx.SetDraftFile(ctx, tenant, f.Release.ID, file); err != nil {
			return err
		}
		if err := tx.InsertVersion(ctx, tenant, store.Version{Skill: f.Release.ID, Version: 1, Name: "release", Category: "git", Description: "d", Body: "body\r\n",
			Override: true, Source: src, SourceModified: true, Actor: "alice", ActorName: "Alice"}, []store.FileRef{{Path: "scripts/run.sh", SHA256: sha}}); err != nil {
			return err
		}
		if err := tx.InsertVersion(ctx, tenant, store.Version{Skill: f.Tdd.ID, Version: 1, Name: "tdd", Category: "ops", Description: "d", ManualOnly: true,
			Actor: "agent-1", ActorName: "agents", Agent: "implementor", Note: "first"}, nil); err != nil {
			return err
		}
		if err := tx.SetPublishedMentions(ctx, tenant, f.Release.ID, []skills.SkillID{f.Tdd.ID}); err != nil {
			return err
		}
		tool, err := tx.InsertTool(ctx, "any-agents", "session_search", "Search sessions")
		if err != nil {
			if !errors.Is(err, skills.ErrConflict) {
				return err
			}
			list, err := tx.ListTools(ctx, tenant, "any-agents")
			if err != nil {
				return err
			}
			tool = list[0].ID
		}
		for _, published := range []bool{false, true} {
			if err := tx.SetToolRefs(ctx, tenant, f.Release.ID, published, []skills.ToolID{tool}); err != nil {
				return err
			}
		}
		f.Release.PublishedVersion, f.Release.Changed, f.Release.Rev, f.Release.DraftRev = 1, false, 3, 4
		if err := tx.UpdateSkillRow(ctx, tenant, f.Release); err != nil {
			return err
		}
		f.Tdd.PublishedVersion = 1
		if err := tx.UpdateSkillRow(ctx, tenant, f.Tdd); err != nil {
			return err
		}
		for _, e := range []store.NewEvent{
			{Skill: f.Release.ID, Action: "skill_created", Actor: "alice", Data: []byte(`{"name":"release"}`)},
			{Action: "category_created", Actor: "agent-1", ActorName: "agents", Agent: "implementor"},
			{Skill: f.Gone.ID, Action: "skill_deleted", Actor: "agent-1", ActorName: "agents", Agent: "implementor", Data: []byte(`{"name":"gone","category":"git"}`)},
		} {
			if _, err := tx.InsertEvent(ctx, tenant, e); err != nil {
				return err
			}
		}
		return tx.SoftDeleteSkill(ctx, tenant, f.Gone.ID)
	})
	return f
}

func ptr(s string) *string { return &s }
