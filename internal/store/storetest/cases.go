package storetest

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// dump is every row of BackupTables as table -> rows.
func dump(t *testing.T, s *store.Store) map[string][]map[string]any {
	t.Helper()
	out := map[string][]map[string]any{}
	if err := s.ExportBackup(t.Context(), func(table string, row map[string]any) error {
		out[table] = append(out[table], row)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// rowsOf is the rows of one tenant in one table.
func rowsOf(d map[string][]map[string]any, table, tenant string) []map[string]any {
	var out []map[string]any
	for _, r := range d[table] {
		if r["tenant_id"] == tenant {
			out = append(out, r)
		}
	}
	return out
}

func roundTrip(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		rel, err := tx.SkillByName(ctx, tenantA, "release")
		if err != nil {
			return err
		}
		if rel.ID != f.Release.ID || rel.Category != "git" || rel.Header != "---\r\nname: release\r\n---\r\n" || rel.PublishedVersion != 1 || rel.Changed ||
			rel.Rev != 3 || rel.DraftRev != 4 || rel.Source == nil || *rel.Source != (store.SkillSource{Repo: "owner/repo", Path: "skills/release", Version: "v1", SHA: "abc", Digest: "dig"}) ||
			!rel.SourceModified || rel.PublishedActorName != "Alice" || rel.PublishedAt.IsZero() || rel.CreatedAt.IsZero() || !rel.DeletedAt.IsZero() || rel.ManualOnly {
			t.Errorf("release: %+v", rel)
		}
		tdd, err := tx.SkillByID(ctx, tenantA, f.Tdd.ID)
		if err != nil || tdd.Source != nil || !tdd.ManualOnly || tdd.PublishedAgent != "implementor" || !tdd.Changed || tdd.SourceModified {
			t.Errorf("tdd: %+v %v", tdd, err)
		}
		if by, err := tx.SkillBySource(ctx, tenantA, "owner/repo", "skills/release"); err != nil || by.ID != rel.ID {
			t.Errorf("SkillBySource: %v %v", by.ID, err)
		}
		cards, err := tx.ListCards(ctx, tenantA, rel.ID)
		if err != nil || len(cards) != 2 || cards[0].Title != "Release" || cards[0].Depth != 0 || cards[0].Heading != nil || !cards[0].NoHeading ||
			cards[1].Parent != cards[0].ID || cards[1].Depth != 1 || cards[1].Body != "a\r\nb" ||
			cards[1].Heading == nil || *cards[1].Heading != "## Steps  " || *cards[1].Lead != "\r\n\r\n" || *cards[1].Tail != "\r\n" || cards[1].SkillName != "release" {
			t.Errorf("cards: %+v %v", cards, err)
		}
		if c, err := tx.GetCard(ctx, tenantA, cards[1].ID); err != nil || c.Rev != 1 || c.UpdatedAt.IsZero() {
			t.Errorf("GetCard: %+v %v", c, err)
		}
		blob, err := tx.GetBlob(ctx, tenantA, f.Sha)
		if err != nil || !reflect.DeepEqual(blob, Binary) {
			t.Errorf("blob: %v %v", blob, err)
		}
		files, err := tx.ListDraftFiles(ctx, tenantA, rel.ID)
		if err != nil || !reflect.DeepEqual(files, []store.FileRef{{Path: "scripts/run.sh", SHA256: f.Sha, Size: int64(len(Binary)), Executable: true}}) {
			t.Errorf("draft files: %+v %v", files, err)
		}
		v, err := tx.GetVersion(ctx, tenantA, rel.ID, 1)
		if err != nil || v.Body != "body\r\n" || !v.Override || !v.SourceModified || v.Source == nil || v.Source.Digest != "dig" || v.ActorName != "Alice" || v.At.IsZero() {
			t.Errorf("version: %+v %v", v, err)
		}
		vf, err := tx.VersionFiles(ctx, tenantA, rel.ID, 1)
		if err != nil || len(vf) != 1 || vf[0].Executable || vf[0].Size != int64(len(Binary)) {
			t.Errorf("version files: %+v %v", vf, err)
		}
		if l, err := tx.ListVersions(ctx, tenantA, f.Tdd.ID); err != nil || len(l) != 1 || l[0].Agent != "implementor" || l[0].Source != nil || l[0].Note != "first" {
			t.Errorf("versions: %+v %v", l, err)
		}
		cats, err := tx.ListCategories(ctx, tenantA)
		if err != nil || len(cats) != 2 || cats[0].Name != "git" || cats[0].Skills != 1 || cats[1].Skills != 1 {
			t.Errorf("categories: %+v %v", cats, err)
		}
		if c, err := tx.CategoryByName(ctx, tenantA, "ops"); err != nil || c.ID != f.Ops {
			t.Errorf("CategoryByName: %+v %v", c, err)
		}
		if _, err := tx.CategoryByName(ctx, tenantA, "nope"); !isErr(err, skills.ErrNotFound) {
			t.Errorf("missing category: %v", err)
		}
		list, err := tx.ListSkills(ctx, tenantA, store.SkillFilter{})
		if err != nil || len(list) != 2 || list[0].Name != "release" || list[1].Name != "tdd" {
			t.Errorf("ListSkills: %+v %v", list, err)
		}
		if l, _ := tx.ListSkills(ctx, tenantA, store.SkillFilter{Category: "ops"}); len(l) != 1 || l[0].Name != "tdd" {
			t.Errorf("category filter: %+v", l)
		}
		if l, _ := tx.ListSkills(ctx, tenantA, store.SkillFilter{PublishedOnly: true}); len(l) != 2 {
			t.Errorf("published filter: %+v", l)
		}
		evs, err := tx.ListEvents(ctx, tenantA, 0, 0, 0, 0)
		if err != nil || len(evs) != 3 || evs[2].Skill != "release" || string(evs[2].Data) != `{"name":"release"}` || evs[1].Skill != "" || string(evs[1].Data) != "{}" ||
			evs[1].Agent != "implementor" || evs[0].Skill != "gone" || evs[2].At.IsZero() || evs[1].Seq >= evs[0].Seq {
			t.Errorf("events: %+v %v", evs, err)
		}
		return nil
	})
	// An empty blob and a blob stored twice.
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		sha, size, err := tx.PutBlob(ctx, tenantA, nil)
		if err != nil || size != 0 {
			t.Errorf("empty blob: %v %v", size, err)
		}
		if b, err := tx.GetBlob(ctx, tenantA, sha); err != nil || len(b) != 0 {
			t.Errorf("empty blob content: %v %v", b, err)
		}
		again, _, err := tx.PutBlob(ctx, tenantA, Binary)
		if again != f.Sha || err != nil {
			t.Errorf("same content, new sha: %v", err)
		}
		return nil
	})
	// Names are unique among live skills.
	err := s.Tx(t.Context(), func(tx *store.Tx) error {
		_, err := tx.InsertSkill(t.Context(), tenantA, store.Skill{Name: "tdd", CategoryID: f.Git, CreatedBy: "x"})
		return err
	})
	if !isErr(err, skills.ErrExists) {
		t.Errorf("second live tdd: %v", err)
	}
	err = s.Tx(t.Context(), func(tx *store.Tx) error {
		_, err := tx.InsertCategory(t.Context(), tenantA, "git")
		return err
	})
	if !isErr(err, skills.ErrExists) {
		t.Errorf("second git: %v", err)
	}
}

// tenantIsolation: every read and write of tenant b finds and changes nothing of a.
func tenantIsolation(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	before := dump(t, s)
	ctx := t.Context()
	nf := func(what string, err error) {
		t.Helper()
		if !isErr(err, skills.ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", what, err)
		}
	}
	cardID := f.ReleaseCards[1]
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.CategoryByName(ctx, tenantB, "git")
		nf("CategoryByName", err)
		_, err = tx.CategoryByID(ctx, tenantB, f.Git)
		nf("CategoryByID", err)
		if l, _ := tx.ListCategories(ctx, tenantB); len(l) != 0 {
			t.Errorf("ListCategories: %v", l)
		}
		_, err = tx.SkillByName(ctx, tenantB, "release")
		nf("SkillByName", err)
		_, err = tx.SkillByID(ctx, tenantB, f.Release.ID)
		nf("SkillByID", err)
		_, err = tx.AnySkillByID(ctx, tenantB, f.Gone.ID)
		nf("AnySkillByID", err)
		_, err = tx.SkillBySource(ctx, tenantB, "owner/repo", "skills/release")
		nf("SkillBySource", err)
		if l, _ := tx.ListSkills(ctx, tenantB, store.SkillFilter{}); len(l) != 0 {
			t.Errorf("ListSkills: %v", l)
		}
		if l, _ := tx.SearchSkills(ctx, tenantB, "release", 0, false); len(l) != 0 {
			t.Errorf("SearchSkills: %v", l)
		}
		if l, _ := tx.ListDeletedSkills(ctx, tenantB); len(l) != 0 {
			t.Errorf("ListDeletedSkills: %v", l)
		}
		if m, _ := tx.NamesOf(ctx, tenantB, []skills.SkillID{f.Release.ID, f.Gone.ID}); len(m) != 0 {
			t.Errorf("NamesOf: %v", m)
		}
		if l, _ := tx.ListCards(ctx, tenantB, f.Release.ID); len(l) != 0 {
			t.Errorf("ListCards: %v", l)
		}
		_, err = tx.GetCard(ctx, tenantB, cardID)
		nf("GetCard", err)
		_, err = tx.GetBlob(ctx, tenantB, f.Sha)
		nf("GetBlob", err)
		if l, _ := tx.ListDraftFiles(ctx, tenantB, f.Release.ID); len(l) != 0 {
			t.Errorf("ListDraftFiles: %v", l)
		}
		_, err = tx.GetVersion(ctx, tenantB, f.Release.ID, 1)
		nf("GetVersion", err)
		if l, _ := tx.ListVersions(ctx, tenantB, f.Release.ID); len(l) != 0 {
			t.Errorf("ListVersions: %v", l)
		}
		if l, _ := tx.VersionFiles(ctx, tenantB, f.Release.ID, 1); len(l) != 0 {
			t.Errorf("VersionFiles: %v", l)
		}
		if l, _ := tx.MentionsOf(ctx, tenantB, f.Tdd.ID); len(l) != 0 {
			t.Errorf("MentionsOf: %v", l)
		}
		if n, e, _ := tx.GraphRows(ctx, tenantB, true); len(n) != 0 || len(e) != 0 {
			t.Errorf("GraphRows: %v %v", n, e)
		}
		if l, _ := tx.ListEvents(ctx, tenantB, 0, 0, 0, 0); len(l) != 0 {
			t.Errorf("ListEvents: %v", l)
		}
		if l, _ := tx.ListEvents(ctx, tenantB, f.Release.ID, 0, 0, 0); len(l) != 0 {
			t.Errorf("ListEvents of skill: %v", l)
		}
		return nil
	})
	// Writes of tenant b: each fails or changes no row; the other tenant's dump stays equal.
	_ = s.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.LockSkill(ctx, tenantB, f.Release.ID)
		nf("LockSkill", err)
		_, err = tx.LockForDelete(ctx, tenantB, f.Release.ID)
		nf("LockForDelete", err)
		if ids, err := tx.LockMentionTargets(ctx, tenantB, []skills.SkillID{f.Release.ID, f.Tdd.ID}); err != nil || len(ids) != 0 {
			t.Errorf("LockMentionTargets: %v %v", ids, err)
		}
		hijack := f.Release
		hijack.Name = "hijacked"
		nf("UpdateSkillRow", tx.UpdateSkillRow(ctx, tenantB, hijack))
		nf("SoftDeleteSkill", tx.SoftDeleteSkill(ctx, tenantB, f.Release.ID))
		nf("UndeleteSkill", tx.UndeleteSkill(ctx, tenantB, f.Gone.ID, "gone", f.Git))
		if ok, err := tx.RenameCategory(ctx, tenantB, f.Git, 1, "x"); ok || err != nil {
			t.Errorf("RenameCategory: %v %v", ok, err)
		}
		if ok, err := tx.DeleteCategory(ctx, tenantB, f.Ops, 1); ok || err != nil {
			t.Errorf("DeleteCategory: %v %v", ok, err)
		}
		_, err = tx.ReplaceCards(ctx, tenantB, f.Release.ID, nil)
		nf("ReplaceCards", err)
		_, err = tx.SaveCards(ctx, tenantB, f.Release.ID, nil, []skills.CardID{cardID}, nil)
		nf("SaveCards", err)
		_, err = tx.SaveCards(ctx, tenantB, f.Release.ID, nil, nil, []store.CardWrite{{Card: store.Card{Title: "x"}}})
		nf("SaveCards add", err)
		nf("SetDraftMentions", tx.SetDraftMentions(ctx, tenantB, cardID, nil))
		nf("SetPublishedMentions", tx.SetPublishedMentions(ctx, tenantB, f.Release.ID, nil))
		nf("SetDraftFile", tx.SetDraftFile(ctx, tenantB, f.Release.ID, store.FileRef{Path: "x", SHA256: f.Sha}))
		nf("DeleteDraftFile", tx.DeleteDraftFile(ctx, tenantB, f.Release.ID, "scripts/run.sh"))
		nf("InsertVersion", tx.InsertVersion(ctx, tenantB, store.Version{Skill: f.Release.ID, Version: 2, Name: "x", Actor: "e"}, nil))
		if n, err := tx.DropUnusedBlobs(ctx, tenantB); n != 0 || err != nil {
			t.Errorf("DropUnusedBlobs: %v %v", n, err)
		}
		return nil // commit what is left, which must be nothing
	})
	// A skill id of tenant a cannot be written into by tenant b under b's own skill.
	bskill := mkSkill(t, s, tenantB, "release")
	if bskill.ID == f.Release.ID {
		t.Fatal("ids collide")
	}
	err := s.Tx(ctx, func(tx *store.Tx) error {
		return tx.SetDraftMentions(ctx, tenantB, mkBCard(t, ctx, tx, bskill.ID), []skills.SkillID{f.Tdd.ID})
	})
	nf("mention of a skill of another tenant", err)
	err = s.Tx(ctx, func(tx *store.Tx) error {
		return tx.SetPublishedMentions(ctx, tenantB, bskill.ID, []skills.SkillID{f.Tdd.ID})
	})
	nf("published mention of a skill of another tenant", err)
	after := dump(t, s)
	for table := range before {
		if !reflect.DeepEqual(rowsOf(before, table, "a"), rowsOf(after, table, "a")) {
			t.Errorf("table %s of tenant a changed", table)
		}
	}
}

func mkBCard(t *testing.T, ctx context.Context, tx *store.Tx, skill skills.SkillID) skills.CardID {
	t.Helper()
	ids, err := tx.ReplaceCards(ctx, tenantB, skill, []store.CardWrite{{Card: store.Card{Title: "b"}}})
	if err != nil {
		t.Fatal(err)
	}
	return ids[0]
}

func renameCategoryStale(t *testing.T, s *store.Store) {
	id := mkCategory(t, s, tenantA, "old")
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if ok, err := tx.RenameCategory(ctx, tenantA, id, 1, "new"); !ok || err != nil {
			t.Errorf("first rename: %v %v", ok, err)
		}
		if ok, err := tx.RenameCategory(ctx, tenantA, id, 1, "newer"); ok || err != nil {
			t.Errorf("stale rename: %v %v, want false", ok, err)
		}
		c, err := tx.CategoryByID(ctx, tenantA, id)
		if err != nil || c.Name != "new" || c.Rev != 2 {
			t.Errorf("category after stale rename: %+v %v", c, err)
		}
		if ok, err := tx.DeleteCategory(ctx, tenantA, id, 1); ok || err != nil {
			t.Errorf("stale delete: %v %v", ok, err)
		}
		_, err = tx.InsertCategory(ctx, tenantA, "taken")
		return err
	})
	err := s.Tx(t.Context(), func(tx *store.Tx) error {
		_, err := tx.RenameCategory(t.Context(), tenantA, id, 2, "taken")
		return err
	})
	if !isErr(err, skills.ErrExists) {
		t.Errorf("rename to a taken name: %v", err)
	}
	// A category in use is not deleted.
	sk := mkSkill(t, s, tenantA, "inuse")
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if ok, err := tx.DeleteCategory(ctx, tenantA, sk.CategoryID, 1); ok || err != nil {
			t.Errorf("delete of a category in use: %v %v", ok, err)
		}
		if ok, err := tx.DeleteCategory(ctx, tenantA, id, 2); !ok || err != nil {
			t.Errorf("delete: %v %v", ok, err)
		}
		return nil
	})
}

func dropUnusedBlobs(t *testing.T, s *store.Store) {
	a := mkSkill(t, s, tenantA, "a")
	gone := mkSkill(t, s, tenantA, "gone")
	var shas [4]string
	write(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		for i, c := range []string{"draft", "version", "deleted", "unused"} {
			if shas[i], _, err = tx.PutBlob(ctx, tenantA, []byte(c)); err != nil {
				return err
			}
		}
		if err := tx.SetDraftFile(ctx, tenantA, a.ID, store.FileRef{Path: "d", SHA256: shas[0]}); err != nil {
			return err
		}
		if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: a.ID, Version: 1, Name: "a", Actor: "u"}, []store.FileRef{{Path: "v", SHA256: shas[1]}}); err != nil {
			return err
		}
		if err := tx.SetDraftFile(ctx, tenantA, gone.ID, store.FileRef{Path: "g", SHA256: shas[2]}); err != nil {
			return err
		}
		return tx.SoftDeleteSkill(ctx, tenantA, gone.ID)
	})
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		// The same content in tenant b is another blob, and stays.
		if _, _, err := tx.PutBlob(ctx, tenantB, []byte("unused")); err != nil {
			return err
		}
		n, err := tx.DropUnusedBlobs(ctx, tenantA)
		if n != 1 || err != nil {
			t.Errorf("dropped %d (%v), want 1", n, err)
		}
		for i, want := range []bool{true, true, true, false} {
			_, err := tx.GetBlob(ctx, tenantA, shas[i])
			if (err == nil) != want {
				t.Errorf("blob %d present = %v, want %v", i, err == nil, want)
			}
		}
		if _, err := tx.GetBlob(ctx, tenantB, shas[3]); err != nil {
			t.Errorf("blob of tenant b: %v", err)
		}
		// A removed draft file frees its blob.
		if err := tx.DeleteDraftFile(ctx, tenantA, a.ID, "d"); err != nil {
			return err
		}
		if n, err := tx.DropUnusedBlobs(ctx, tenantA); n != 1 || err != nil {
			t.Errorf("second drop %d (%v), want 1", n, err)
		}
		if err := tx.DeleteDraftFile(ctx, tenantA, a.ID, "d"); !isErr(err, skills.ErrNotFound) {
			t.Errorf("delete of a missing file: %v", err)
		}
		return nil
	})
}

func versionNumberRepeats(t *testing.T, s *store.Store) {
	a := mkSkill(t, s, tenantA, "a")
	v := store.Version{Skill: a.ID, Version: 1, Name: "a", Actor: "u"}
	write(t, s, func(ctx context.Context, tx *store.Tx) error { return tx.InsertVersion(ctx, tenantA, v, nil) })
	err := s.Tx(t.Context(), func(tx *store.Tx) error { return tx.InsertVersion(t.Context(), tenantA, v, nil) })
	if !isErr(err, skills.ErrConflict) {
		t.Fatalf("repeated version: %v, want ErrConflict", err)
	}
}

func softDeleteKeepsContent(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	// Give the skill to delete more to keep: a file, a version, mentions in both directions.
	var g store.Skill
	var cardIDs []skills.CardID
	write(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		g = mkSkillTx(t, ctx, tx, "doomed", f.Git)
		if cardIDs, err = tx.ReplaceCards(ctx, tenantA, g.ID, []store.CardWrite{{Card: store.Card{Title: "keep me"}}}); err != nil {
			return err
		}
		if err := tx.SetDraftMentions(ctx, tenantA, cardIDs[0], []skills.SkillID{f.Tdd.ID, g.ID}); err != nil {
			return err
		}
		if err := tx.SetPublishedMentions(ctx, tenantA, g.ID, []skills.SkillID{f.Tdd.ID}); err != nil {
			return err
		}
		if err := tx.SetDraftFile(ctx, tenantA, g.ID, store.FileRef{Path: "f", SHA256: f.Sha}); err != nil {
			return err
		}
		if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: g.ID, Version: 1, Name: "doomed", Actor: "u"}, []store.FileRef{{Path: "f", SHA256: f.Sha}}); err != nil {
			return err
		}
		g.PublishedVersion = 1
		if err := tx.UpdateSkillRow(ctx, tenantA, g); err != nil {
			return err
		}
		_, err = tx.InsertEvent(ctx, tenantA, store.NewEvent{Skill: g.ID, Action: "skill_deleted", Actor: "alice", ActorName: "Alice", Data: json.RawMessage(`{"name":"doomed","category":"git"}`)})
		return err
	})
	before := dump(t, s)
	write(t, s, func(ctx context.Context, tx *store.Tx) error { return tx.SoftDeleteSkill(ctx, tenantA, g.ID) })
	after := dump(t, s)
	for _, table := range []string{"cards", "draft_files", "blobs", "skill_versions", "version_files", "events", "skills", "categories"} {
		if len(before[table]) != len(after[table]) {
			t.Errorf("%s rows %d, want %d: the soft delete removed content", table, len(after[table]), len(before[table]))
		}
	}
	if len(after["draft_mentions"]) != len(before["draft_mentions"])-2 || len(after["published_mentions"]) != len(before["published_mentions"])-1 {
		t.Errorf("mention rows %d/%d -> %d/%d, want 2 and 1 fewer", len(before["draft_mentions"]), len(before["published_mentions"]), len(after["draft_mentions"]), len(after["published_mentions"]))
	}
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		if _, err := tx.SkillByName(ctx, tenantA, "doomed"); !isErr(err, skills.ErrNotFound) {
			t.Errorf("SkillByName: %v", err)
		}
		if _, err := tx.SkillByID(ctx, tenantA, g.ID); !isErr(err, skills.ErrNotFound) {
			t.Errorf("SkillByID: %v", err)
		}
		if got, err := tx.AnySkillByID(ctx, tenantA, g.ID); err != nil || got.CategoryID != 0 || got.DeletedAt.IsZero() || got.Name != "doomed" {
			t.Errorf("AnySkillByID: %+v %v", got, err)
		}
		if l, _ := tx.ListSkills(ctx, tenantA, store.SkillFilter{}); len(l) != 2 {
			t.Errorf("ListSkills sees %d skills, want 2", len(l))
		}
		if l, _ := tx.SearchSkills(ctx, tenantA, "doomed", 0, false); len(l) != 0 {
			t.Errorf("SearchSkills finds a deleted skill: %v", l)
		}
		if _, err := tx.GetCard(ctx, tenantA, cardIDs[0]); !isErr(err, skills.ErrNotFound) {
			t.Errorf("GetCard of a deleted skill: %v", err)
		}
		if l, _ := tx.ListCards(ctx, tenantA, g.ID); len(l) != 0 {
			t.Errorf("ListCards of a deleted skill: %v", l)
		}
		if l, _ := tx.ListDraftFiles(ctx, tenantA, g.ID); len(l) != 0 {
			t.Errorf("ListDraftFiles of a deleted skill: %v", l)
		}
		if l, _ := tx.ListVersions(ctx, tenantA, g.ID); len(l) != 0 {
			t.Errorf("ListVersions of a deleted skill: %v", l)
		}
		if _, err := tx.GetVersion(ctx, tenantA, g.ID, 1); !isErr(err, skills.ErrNotFound) {
			t.Errorf("GetVersion of a deleted skill: %v", err)
		}
		if m, _ := tx.MentionsOf(ctx, tenantA, f.Tdd.ID); len(m) != 2 {
			t.Errorf("MentionsOf tdd after the delete: %+v", m)
		}
		if _, err := tx.SkillBySource(ctx, tenantA, "owner/repo", "gone"); !isErr(err, skills.ErrNotFound) {
			t.Errorf("SkillBySource: %v", err)
		}
		dl, err := tx.ListDeletedSkills(ctx, tenantA)
		if err != nil || len(dl) != 2 {
			t.Fatalf("ListDeletedSkills: %+v %v", dl, err)
		}
		// Newest first: doomed was deleted after gone.
		if d := dl[0]; d.ID != g.ID || d.Name != "doomed" || d.Category != "git" || d.Version != 1 || d.By != "Alice" || d.Agent != "" || d.DeletedAt.IsZero() {
			t.Errorf("doomed: %+v", d)
		}
		if d := dl[1]; d.ID != f.Gone.ID || d.Name != "gone" || d.Category != "git" || d.Version != 0 || d.By != "agents" || d.Agent != "implementor" {
			t.Errorf("gone: %+v", d)
		}
		names, err := tx.NamesOf(ctx, tenantA, []skills.SkillID{f.Gone.ID, f.Release.ID, 9999})
		if err != nil || len(names) != 2 || names[f.Gone.ID] != "gone" || names[f.Release.ID] != "release" {
			t.Errorf("NamesOf: %v %v", names, err)
		}
		return nil
	})
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if ids, err := tx.LockMentionTargets(ctx, tenantA, []skills.SkillID{g.ID, f.Tdd.ID}); err != nil || len(ids) != 1 || ids[0] != f.Tdd.ID {
			t.Errorf("LockMentionTargets: %v %v", ids, err)
		}
		return nil
	})
	err := s.Tx(t.Context(), func(tx *store.Tx) error { return tx.SoftDeleteSkill(t.Context(), tenantA, g.ID) })
	if !isErr(err, skills.ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
}

func mkSkillTx(t *testing.T, ctx context.Context, tx *store.Tx, name string, cat int64) store.Skill {
	t.Helper()
	sk, err := tx.InsertSkill(ctx, tenantA, store.Skill{Name: name, CategoryID: cat, CreatedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	return sk
}

func undeleteSkillRow(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if err := tx.UndeleteSkill(ctx, tenantA, f.Release.ID, "x", f.Git); !isErr(err, skills.ErrNotFound) {
			t.Errorf("undelete of a live skill: %v", err)
		}
		if err := tx.UndeleteSkill(ctx, tenantA, f.Gone.ID, "gone2", f.Ops); err != nil {
			return err
		}
		g, err := tx.SkillByName(ctx, tenantA, "gone2")
		if err != nil || g.ID != f.Gone.ID || g.Category != "ops" || !g.DeletedAt.IsZero() || g.Rev != f.Gone.Rev+1 {
			t.Errorf("undeleted: %+v %v", g, err)
		}
		if cards, err := tx.ListCards(ctx, tenantA, g.ID); err != nil || len(cards) != 1 {
			t.Errorf("cards after undelete: %v %v", cards, err)
		}
		return nil
	})
	// The live name and live source indexes refuse a second owner.
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if err := tx.SoftDeleteSkill(ctx, tenantA, f.Release.ID); err != nil {
			return err
		}
		src := &store.SkillSource{Repo: "owner/repo", Path: "skills/release", Digest: "d2"}
		return nil2(tx.InsertSkill(ctx, tenantA, store.Skill{Name: "release", CategoryID: f.Git, CreatedBy: "u", Source: src}))
	})
	err := s.Tx(t.Context(), func(tx *store.Tx) error {
		return tx.UndeleteSkill(t.Context(), tenantA, f.Release.ID, "release", f.Git)
	})
	if !isErr(err, skills.ErrExists) {
		t.Errorf("undelete onto a taken name and source: %v", err)
	}
	err = s.Tx(t.Context(), func(tx *store.Tx) error {
		return tx.UndeleteSkill(t.Context(), tenantA, f.Release.ID, "release-2", f.Git)
	})
	if !isErr(err, skills.ErrExists) {
		t.Errorf("undelete onto a taken source: %v", err)
	}
}

func nil2(_ store.Skill, err error) error { return err }

func purgeTenant(t *testing.T, s *store.Store) {
	Fill(t, s, tenantA)
	Fill(t, s, tenantB)
	// Tenant b has a second blob only it uses and an event about no skill.
	all := dump(t, s)
	for _, tb := range store.BackupTables {
		if tb.Global {
			continue
		}
		if len(rowsOf(all, tb.Name, "a")) == 0 || len(rowsOf(all, tb.Name, "b")) == 0 {
			t.Fatalf("Fill left table %s empty for a tenant: the test would prove nothing", tb.Name)
		}
	}
	before := dump(t, s)
	var counts map[string]int64
	write(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		counts, err = tx.PurgeTenant(ctx, tenantB)
		return err
	})
	after := dump(t, s)
	global := 0
	for _, tb := range store.BackupTables {
		if tb.Global {
			global++
			if !reflect.DeepEqual(before[tb.Name], after[tb.Name]) || len(after[tb.Name]) == 0 {
				t.Errorf("%s: a tenant purge changed a global table", tb.Name)
			}
			continue
		}
		if r := rowsOf(after, tb.Name, "b"); len(r) != 0 {
			t.Errorf("%s still holds %d rows of tenant b", tb.Name, len(r))
		}
		if want := int64(len(rowsOf(before, tb.Name, "b"))); counts[tb.Name] != want {
			t.Errorf("%s: reported %d, removed %d", tb.Name, counts[tb.Name], want)
		}
		if !reflect.DeepEqual(rowsOf(before, tb.Name, "a"), rowsOf(after, tb.Name, "a")) {
			t.Errorf("%s: rows of tenant a changed", tb.Name)
		}
	}
	if len(counts) != len(store.BackupTables)-global {
		t.Errorf("counts for %d tables, want %d", len(counts), len(store.BackupTables)-global)
	}
	// Purging again removes nothing, and an empty tenant is refused.
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		c, err := tx.PurgeTenant(ctx, tenantB)
		for table, n := range c {
			if n != 0 {
				t.Errorf("second purge removed %d from %s", n, table)
			}
		}
		if err != nil {
			return err
		}
		if _, err := tx.PurgeTenant(ctx, ""); !isErr(err, skills.ErrInvalid) {
			t.Errorf("empty tenant: %v", err)
		}
		return nil
	})
}

func cardsKeepTreeOrder(t *testing.T, s *store.Store) {
	sk := mkSkill(t, s, tenantA, "tree")
	var ids []skills.CardID
	write(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		ids, err = tx.ReplaceCards(ctx, tenantA, sk.ID, []store.CardWrite{
			{Card: store.Card{Title: "A", Position: 0}},
			{Card: store.Card{Title: "A2", Position: 1}, Under: 1},
			{Card: store.Card{Title: "A1", Position: 0}, Under: 1},
			{Card: store.Card{Title: "B", Position: 1}},
			{Card: store.Card{Title: "A1a", Position: 0}, Under: 3},
		})
		return err
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		l, err := tx.ListCards(ctx, tenantA, sk.ID)
		var got []string
		for _, c := range l {
			got = append(got, strings.Repeat("-", c.Depth)+c.Title)
		}
		if want := "A,-A1,--A1a,-A2,B"; err != nil || strings.Join(got, ",") != want {
			t.Errorf("order %v (%v), want %s", got, err, want)
		}
		return nil
	})
	// A card of the replaced tree is gone, and a bad Under is refused.
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if _, err := tx.ReplaceCards(ctx, tenantA, sk.ID, []store.CardWrite{{Card: store.Card{Title: "only"}}}); err != nil {
			return err
		}
		if _, err := tx.GetCard(ctx, tenantA, ids[0]); !isErr(err, skills.ErrNotFound) {
			t.Errorf("old card: %v", err)
		}
		return nil
	})
	err := s.Tx(t.Context(), func(tx *store.Tx) error {
		_, err := tx.ReplaceCards(t.Context(), tenantA, sk.ID, []store.CardWrite{{Card: store.Card{Title: "x"}, Under: 2}})
		return err
	})
	if !isErr(err, skills.ErrInvalid) {
		t.Errorf("Under past the end: %v", err)
	}
}

func saveCardsAddsUnderNew(t *testing.T, s *store.Store) {
	sk := mkSkill(t, s, tenantA, "save")
	ids := mkCards(t, s, tenantA, sk.ID) // Root, and Child below it
	var added []skills.CardID
	write(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		if err := tx.SetDraftMentions(ctx, tenantA, ids[1], []skills.SkillID{sk.ID}); err != nil {
			return err
		}
		root, _ := tx.GetCard(ctx, tenantA, ids[0])
		child, _ := tx.GetCard(ctx, tenantA, ids[1])
		root.Rev, root.Body = 2, "changed"
		// A new card goes below the root, a card below that one, and the old child
		// moves below the first new card; the child's own rev grows.
		child.Rev, child.Position = 2, 0
		added, err = tx.SaveCards(ctx, tenantA, sk.ID,
			[]store.CardWrite{{Card: root}, {Card: child, Under: 1}},
			nil,
			[]store.CardWrite{{Card: store.Card{Title: "New", Parent: root.ID}}, {Card: store.Card{Title: "Newer", Position: 1}, Under: 1}})
		return err
	})
	if len(added) != 2 {
		t.Fatalf("added ids %v", added)
	}
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		l, err := tx.ListCards(ctx, tenantA, sk.ID)
		var got []string
		for _, c := range l {
			got = append(got, strings.Repeat("-", c.Depth)+c.Title)
		}
		if want := "Root,-New,--Child,--Newer"; err != nil || strings.Join(got, ",") != want {
			t.Errorf("tree %v (%v), want %s", got, err, want)
		}
		if c, _ := tx.GetCard(ctx, tenantA, ids[0]); c.Rev != 2 || c.Body != "changed" {
			t.Errorf("root: %+v", c)
		}
		return nil
	})
	// Removing a card removes its draft mentions; a card left under a removed one is refused.
	if m := dumpMentions(t, s); m != 1 {
		t.Fatalf("draft mentions %d, want 1", m)
	}
	err := s.Tx(t.Context(), func(tx *store.Tx) error {
		_, err := tx.SaveCards(t.Context(), tenantA, sk.ID, nil, []skills.CardID{added[0]}, nil)
		return err
	})
	if err == nil {
		t.Error("a card was left below a removed one")
	}
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.SaveCards(ctx, tenantA, sk.ID, nil, []skills.CardID{ids[1]}, nil)
		return err
	})
	if m := dumpMentions(t, s); m != 0 {
		t.Errorf("draft mentions %d after the card went, want 0", m)
	}
	err = s.Tx(t.Context(), func(tx *store.Tx) error {
		_, err := tx.SaveCards(t.Context(), tenantA, sk.ID, []store.CardWrite{{Card: store.Card{ID: 999999, Title: "x"}}}, nil, nil)
		return err
	})
	if !isErr(err, skills.ErrNotFound) {
		t.Errorf("update of a missing card: %v", err)
	}
}

func dumpMentions(t *testing.T, s *store.Store) int {
	t.Helper()
	return len(dump(t, s)["draft_mentions"])
}

func mentionRows(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	_ = s.Tx(t.Context(), func(tx *store.Tx) error {
		ctx := t.Context()
		m, err := tx.MentionsOf(ctx, tenantA, f.Tdd.ID)
		if err != nil || len(m) != 2 || m[0].Skill != "release" || m[0].Card != f.ReleaseCards[1] || m[0].CardTitle != "Steps" || m[0].Version != 0 ||
			m[1].Skill != "release" || m[1].Card != 0 || m[1].Version != 1 {
			t.Errorf("MentionsOf: %+v %v", m, err)
		}
		nodes, edges, err := tx.GraphRows(ctx, tenantA, true)
		if err != nil || len(nodes) != 2 || len(edges) != 1 || edges[0] != (store.GraphEdge{From: "release", To: "tdd"}) {
			t.Errorf("draft graph: %v %v %v", nodes, edges, err)
		}
		if _, edges, _ := tx.GraphRows(ctx, tenantA, false); len(edges) != 1 {
			t.Errorf("published graph edges: %v", edges)
		}
		// A mention of a deleted or foreign skill is refused and leaves the old rows.
		if err := tx.SetDraftMentions(ctx, tenantA, f.ReleaseCards[1], []skills.SkillID{f.Tdd.ID, f.Gone.ID}); !isErr(err, skills.ErrNotFound) {
			t.Errorf("mention of a deleted skill: %v", err)
		}
		return errors.New("roll back")
	})
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		// Self mentions and duplicates are stored once.
		if err := tx.SetDraftMentions(ctx, tenantA, f.ReleaseCards[1], []skills.SkillID{f.Release.ID, f.Tdd.ID, f.Release.ID}); err != nil {
			return err
		}
		m, _ := tx.MentionsOf(ctx, tenantA, f.Release.ID)
		if len(m) != 1 || m[0].Skill != "release" {
			t.Errorf("self mention: %+v", m)
		}
		if err := tx.SetDraftMentions(ctx, tenantA, f.ReleaseCards[1], nil); err != nil {
			return err
		}
		if m, _ := tx.MentionsOf(ctx, tenantA, f.Tdd.ID); len(m) != 1 || m[0].Version != 1 {
			t.Errorf("after clearing: %+v", m)
		}
		return nil
	})
}

func searchSkills(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		// A published version of tdd with its own words; the draft says something else.
		if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: f.Tdd.ID, Version: 2, Name: "tdd", Category: "ops", Description: "Write the TEST first",
			Trigger: "when writing code", Body: "red green refactor", Actor: "u"}, nil); err != nil {
			return err
		}
		f.Tdd.PublishedVersion, f.Tdd.Description = 2, "secret draft words"
		return tx.UpdateSkillRow(ctx, tenantA, f.Tdd)
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		for _, c := range []struct {
			q    string
			want []string
		}{
			{"TDD", []string{"tdd"}}, {"write the test", []string{"tdd"}}, {"WHEN WRITING", []string{"tdd"}}, {"green", []string{"tdd"}},
			{"secret draft", nil}, {"cuts a release", nil}, {"rel", []string{"release"}}, {"100%", nil}, {"_", nil},
		} {
			l, err := tx.SearchSkills(ctx, tenantA, c.q, 0, false)
			var got []string
			for _, sk := range l {
				got = append(got, sk.Name)
			}
			if err != nil || strings.Join(got, ",") != strings.Join(c.want, ",") {
				t.Errorf("search %q: %v (%v), want %v", c.q, got, err, c.want)
			}
		}
		if l, _ := tx.SearchSkills(ctx, tenantA, "e", 1, true); len(l) != 1 {
			t.Errorf("limit: %d", len(l))
		}
		return nil
	})
}

func eventsFilters(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	Fill(t, s, tenantB)
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		all, _ := tx.ListEvents(ctx, tenantA, 0, 0, 0, 0)
		if len(all) != 3 {
			t.Fatalf("events %d", len(all))
		}
		if l, _ := tx.ListEvents(ctx, tenantA, f.Release.ID, 0, 0, 0); len(l) != 1 || l[0].Action != "skill_created" {
			t.Errorf("by skill: %+v", l)
		}
		if l, _ := tx.ListEvents(ctx, tenantA, 0, all[2].Seq, 0, 0); len(l) != 2 || l[0].Seq != all[1].Seq || l[1].Seq != all[0].Seq {
			t.Errorf("after: %+v", l)
		}
		// Newest first: the limit keeps the newest, and before walks back.
		if l, _ := tx.ListEvents(ctx, tenantA, 0, 0, 0, 2); len(l) != 2 || l[0].Seq != all[0].Seq || l[1].Seq != all[1].Seq {
			t.Errorf("limit: %+v", l)
		}
		if l, _ := tx.ListEvents(ctx, tenantA, 0, 0, all[1].Seq, 5); len(l) != 1 || l[0].Seq != all[2].Seq {
			t.Errorf("before: %+v", l)
		}
		if l, _ := tx.ListPublishedEvents(ctx, tenantA, 0, all[0].Seq, 1); len(l) != 1 || l[0].Seq >= all[0].Seq {
			t.Errorf("published before: %+v", l)
		}
		return nil
	})
}

// errorTextsStayClean provokes unique, foreign key and missing-row failures:
// every error that wraps a sentinel is shown to callers, so it carries none of
// the SQL, constraint or column names, ids or rows of another tenant.
func errorTextsStayClean(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	bs := mkSkill(t, s, tenantB, "secret-b")
	cats := map[string]int64{}
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		c, _ := tx.CategoryByName(ctx, tenantB, "cat-secret-b")
		cats["b"] = c.ID
		return nil
	})
	src := &store.SkillSource{Repo: "owner/repo", Path: "skills/release", Digest: "x"}
	dup := f.Release
	dup.Name = "tdd"
	missingSha := strings.Repeat("0", 64)
	cases := []struct {
		name string
		want error
		fn   func(ctx context.Context, tx *store.Tx) error
	}{
		{"dup name", skills.ErrExists, func(ctx context.Context, tx *store.Tx) error {
			return nil2(tx.InsertSkill(ctx, tenantA, store.Skill{Name: "tdd", CategoryID: f.Git, CreatedBy: "u"}))
		}},
		{"dup source", skills.ErrExists, func(ctx context.Context, tx *store.Tx) error {
			return nil2(tx.InsertSkill(ctx, tenantA, store.Skill{Name: "other", CategoryID: f.Git, CreatedBy: "u", Source: src}))
		}},
		{"dup rename", skills.ErrExists, func(ctx context.Context, tx *store.Tx) error { return tx.UpdateSkillRow(ctx, tenantA, dup) }},
		{"dup category", skills.ErrExists, func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.InsertCategory(ctx, tenantA, "git")
			return err
		}},
		{"rename category to taken", skills.ErrExists, func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.RenameCategory(ctx, tenantA, f.Ops, 1, "git")
			return err
		}},
		{"undelete onto taken name", skills.ErrExists, func(ctx context.Context, tx *store.Tx) error {
			return tx.UndeleteSkill(ctx, tenantA, f.Gone.ID, "tdd", f.Git)
		}},
		{"skill in another tenant's category", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			return nil2(tx.InsertSkill(ctx, tenantA, store.Skill{Name: "x", CategoryID: cats["b"], CreatedBy: "u"}))
		}},
		{"update to another tenant's category", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			u := f.Tdd
			u.CategoryID = cats["b"]
			return tx.UpdateSkillRow(ctx, tenantA, u)
		}},
		{"undelete into another tenant's category", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			return tx.UndeleteSkill(ctx, tenantA, f.Gone.ID, "back", cats["b"])
		}},
		{"draft file with a missing blob", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			return tx.SetDraftFile(ctx, tenantA, f.Release.ID, store.FileRef{Path: "p", SHA256: missingSha})
		}},
		{"version file with a missing blob", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			return tx.InsertVersion(ctx, tenantA, store.Version{Skill: f.Tdd.ID, Version: 2, Name: "tdd", Actor: "u"}, []store.FileRef{{Path: "p", SHA256: missingSha}})
		}},
		{"version twice", skills.ErrConflict, func(ctx context.Context, tx *store.Tx) error {
			return tx.InsertVersion(ctx, tenantA, store.Version{Skill: f.Tdd.ID, Version: 1, Name: "tdd", Actor: "u"}, nil)
		}},
		{"same file twice in a version", skills.ErrConflict, func(ctx context.Context, tx *store.Tx) error {
			return tx.InsertVersion(ctx, tenantA, store.Version{Skill: f.Tdd.ID, Version: 5, Name: "tdd", Actor: "u"},
				[]store.FileRef{{Path: "p", SHA256: f.Sha}, {Path: "p", SHA256: f.Sha}})
		}},
		{"version of another tenant's skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			return tx.InsertVersion(ctx, tenantA, store.Version{Skill: bs.ID, Version: 1, Name: "x", Actor: "u"}, nil)
		}},
		{"mention of another tenant's skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			return tx.SetDraftMentions(ctx, tenantA, f.ReleaseCards[1], []skills.SkillID{bs.ID})
		}},
		{"card of another tenant's skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.SaveCards(ctx, tenantA, bs.ID, nil, nil, nil)
			return err
		}},
		{"missing card", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.GetCard(ctx, tenantA, 987654)
			return err
		}},
		{"missing version", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.GetVersion(ctx, tenantA, f.Tdd.ID, 77)
			return err
		}},
		{"missing blob", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.GetBlob(ctx, tenantA, missingSha)
			return err
		}},
		{"missing file", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			return tx.DeleteDraftFile(ctx, tenantA, f.Release.ID, "nope")
		}},
		{"missing skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.SkillByName(ctx, tenantA, "nope")
			return err
		}},
		{"bad tree", skills.ErrInvalid, func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.ReplaceCards(ctx, tenantA, f.Tdd.ID, []store.CardWrite{{Card: store.Card{Title: "x"}, Under: 4}})
			return err
		}},
	}
	forbidden := []string{"tenant_id", "constraint", "violates", "unique", "foreign", "sqlstate", "skills_live", "insert", "select", "update ", "pg_", "sqlite",
		"secret-b", "cat-secret", "(", "}", "key"}
	for _, c := range cases {
		err := s.Tx(t.Context(), func(tx *store.Tx) error { return c.fn(t.Context(), tx) })
		if !isErr(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
			continue
		}
		text := strings.ToLower(err.Error())
		for _, bad := range forbidden {
			if strings.Contains(text, bad) {
				t.Errorf("%s: the error text %q contains %q", c.name, err.Error(), bad)
			}
		}
		for _, id := range []skills.SkillID{f.Release.ID, f.Tdd.ID, f.Gone.ID, bs.ID} {
			if strings.Contains(text, " "+itoa(int(id))) && !strings.Contains(text, "version") {
				t.Errorf("%s: the error text %q carries an id", c.name, err.Error())
			}
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
