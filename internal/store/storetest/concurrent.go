package storetest

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// Two writers of one version number: the second blocks on the first's row and
// then conflicts.
func concurrentVersionConflicts(t *testing.T, s *store.Store) {
	a := mkSkill(t, s, tenantA, "a")
	v := store.Version{Skill: a.ID, Version: 1, Name: "a", Actor: "u"}
	first := startFirst(s, t.Context(), func(ctx context.Context, tx *store.Tx) error { return tx.InsertVersion(ctx, tenantA, v, nil) })
	second := make(chan error, 1)
	go func() {
		second <- s.Tx(t.Context(), func(tx *store.Tx) error { return tx.InsertVersion(t.Context(), tenantA, v, nil) })
	}()
	if err := first.commitWhenBlocked(t); err != nil {
		t.Fatal(err)
	}
	if err := <-second; !isErr(err, skills.ErrConflict) {
		t.Fatalf("second concurrent writer of version 1: %v, want ErrConflict", err)
	}
}

// LockSkill is exclusive: the second writer waits for the first to commit and
// then sees what it wrote.
func concurrentLockSkillSerializes(t *testing.T, s *store.Store) {
	a := mkSkill(t, s, tenantA, "a")
	first := startFirst(s, t.Context(), func(ctx context.Context, tx *store.Tx) error {
		sk, err := tx.LockSkill(ctx, tenantA, a.ID)
		if err != nil {
			return err
		}
		sk.Description, sk.DraftRev = "first", sk.DraftRev+1
		return tx.UpdateSkillRow(ctx, tenantA, sk)
	})
	var seen store.Skill
	second := make(chan error, 1)
	go func() {
		second <- s.Tx(t.Context(), func(tx *store.Tx) (err error) {
			seen, err = tx.LockSkill(t.Context(), tenantA, a.ID)
			return err
		})
	}()
	if err := first.commitWhenBlocked(t); err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if seen.Description != "first" || seen.DraftRev != a.DraftRev+1 {
		t.Fatalf("second writer locked the old row: %+v", seen)
	}
}

// A mention writer holds KEY SHARE on the target: the deleter waits, and after
// the mention commits it finds it.
func deleteWaitsForMentionWriter(t *testing.T, s *store.Store) {
	a, b := mkSkill(t, s, tenantA, "a"), mkSkill(t, s, tenantA, "b")
	cards := mkCards(t, s, tenantA, b.ID)
	first := startFirst(s, t.Context(), func(ctx context.Context, tx *store.Tx) error {
		ids, err := tx.LockMentionTargets(ctx, tenantA, []skills.SkillID{a.ID})
		if err != nil || len(ids) != 1 {
			t.Errorf("LockMentionTargets: %v %v", ids, err)
		}
		return tx.SetDraftMentions(ctx, tenantA, cards[0], ids)
	})
	var found []skills.Mention
	second := make(chan error, 1)
	go func() {
		second <- s.Tx(t.Context(), func(tx *store.Tx) error {
			if _, err := tx.LockForDelete(t.Context(), tenantA, a.ID); err != nil {
				return err
			}
			var err error
			found, err = tx.MentionsOf(t.Context(), tenantA, a.ID)
			return err
		})
	}()
	if err := first.commitWhenBlocked(t); err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].Skill != "b" {
		t.Fatalf("the deleter did not see the mention that committed first: %+v", found)
	}
}

// A deleter holds FOR UPDATE: the mention writer waits, and after the delete
// commits the target is gone, not locked.
func mentionWriterSeesCommittedDelete(t *testing.T, s *store.Store) {
	a, b := mkSkill(t, s, tenantA, "a"), mkSkill(t, s, tenantA, "b")
	first := startFirst(s, t.Context(), func(ctx context.Context, tx *store.Tx) error {
		if _, err := tx.LockForDelete(ctx, tenantA, a.ID); err != nil {
			return err
		}
		if m, err := tx.MentionsOf(ctx, tenantA, a.ID); err != nil || len(m) != 0 {
			t.Errorf("mentions before delete: %v %v", m, err)
		}
		return tx.SoftDeleteSkill(ctx, tenantA, a.ID)
	})
	var got []skills.SkillID
	second := make(chan error, 1)
	go func() {
		second <- s.Tx(t.Context(), func(tx *store.Tx) (err error) {
			got, err = tx.LockMentionTargets(t.Context(), tenantA, []skills.SkillID{a.ID, b.ID})
			return err
		})
	}()
	if err := first.commitWhenBlocked(t); err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != b.ID {
		t.Fatalf("the mention writer still saw the deleted skill: %v", got)
	}
}

// The lock of an edit (FOR NO KEY UPDATE) does not hold up mention checks of
// other skills, which would serialize every edit with every mention.
func noKeyLockDoesNotBlockMentions(t *testing.T, s *store.Store) {
	a := mkSkill(t, s, tenantA, "a")
	first := startFirst(s, t.Context(), func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.LockSkill(ctx, tenantA, a.ID)
		return err
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := s.Tx(ctx, func(tx *store.Tx) error {
		ids, err := tx.LockMentionTargets(ctx, tenantA, []skills.SkillID{a.ID})
		if len(ids) != 1 {
			t.Errorf("LockMentionTargets: %v", ids)
		}
		return err
	})
	close(first.release)
	if e := <-first.done; e != nil {
		t.Fatal(e)
	}
	if err != nil {
		t.Fatalf("a mention check waited for an edit lock: %v", err)
	}
}

// Many writers of tenant a and a purge of tenant b at once: nothing of a is lost.
func concurrentPurgeAndWrite(t *testing.T, s *store.Store) {
	Fill(t, s, tenantB)
	var wg sync.WaitGroup
	errs := make(chan error, 9)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- s.Tx(t.Context(), func(tx *store.Tx) error {
				c, err := tx.InsertCategory(t.Context(), tenantA, "c"+string(rune('a'+i)))
				if err != nil {
					return err
				}
				_, err = tx.InsertSkill(t.Context(), tenantA, store.Skill{Name: "s" + string(rune('a'+i)), CategoryID: c.ID, CreatedBy: "u"})
				return err
			})
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		errs <- s.Tx(t.Context(), func(tx *store.Tx) error { _, err := tx.PurgeTenant(t.Context(), tenantB); return err })
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	d := dump(t, s)
	if len(rowsOf(d, "skills", "a")) != 8 || len(rowsOf(d, "skills", "b")) != 0 {
		t.Errorf("skills of a: %d, of b: %d", len(rowsOf(d, "skills", "a")), len(rowsOf(d, "skills", "b")))
	}
}
