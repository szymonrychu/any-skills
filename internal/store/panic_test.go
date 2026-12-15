package store

import (
	"context"
	"testing"
	"time"
)

func TestPanicRollsBackAndNextWriteWorks(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("the panic was swallowed")
				}
			}()
			_ = s.Tx(t.Context(), func(tx *Tx) error {
				if _, err := tx.InsertCategory(t.Context(), "a", "lost"); err != nil {
					t.Error(err)
				}
				panic("boom")
			})
		}()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		if err := s.Tx(ctx, func(tx *Tx) error {
			_, err := tx.InsertCategory(ctx, "a", "kept")
			return err
		}); err != nil {
			t.Fatalf("the write after a panic: %v", err)
		}
		if err := s.Read(ctx, func(tx *Tx) error {
			l, err := tx.ListCategories(ctx, "a")
			if err != nil || len(l) != 1 || l[0].Name != "kept" {
				t.Errorf("categories %v %v: the panicking transaction was committed", l, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}

// A cycle that no store call can write (here made by raw SQL) is an error when
// read, not cards that silently vanish.
func TestListCardsRefusesACycle(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		fill(t, s)
		mustExec(t, s, "UPDATE cards SET parent_id = 1 WHERE id = 2", "UPDATE cards SET parent_id = 2 WHERE id = 1")
		err := s.Read(t.Context(), func(tx *Tx) error {
			_, err := tx.ListCards(t.Context(), "a", 1)
			return err
		})
		if err == nil {
			t.Fatal("cards of a cycle listed without error")
		}
	})
}

// Rows that no store call writes (made by raw SQL) are left out of reads: a
// mention row of a deleted skill, and a deleted skill that kept its category.
func TestReadsLeaveOutDeletedByRawRows(t *testing.T) {
	eachDialect(t, func(t *testing.T, s *Store) {
		fill(t, s)
		// Skill 1 (release, category git) is mentioned by card 2 below; delete it
		// without the cleanup SoftDeleteSkill does.
		mustExec(t, s,
			"INSERT INTO draft_mentions (tenant_id, skill_id, card_id, target_id) VALUES ('a', 1, 1, 1)",
			"INSERT INTO published_mentions (tenant_id, skill_id, target_id) VALUES ('a', 1, 1)",
			"UPDATE skills SET deleted_at = {now} WHERE id = 1")
		err := s.Read(t.Context(), func(tx *Tx) error {
			m, err := tx.MentionsOf(t.Context(), "a", 2)
			if err != nil || len(m) != 0 {
				t.Errorf("mentions of tdd by a deleted skill: %+v %v", m, err)
			}
			if m, _ := tx.MentionsOf(t.Context(), "a", 1); len(m) != 0 {
				t.Errorf("mentions of a deleted skill by itself: %+v", m)
			}
			c, err := tx.CategoryByName(t.Context(), "a", "git")
			if err != nil || c.Skills != 0 {
				t.Errorf("git counts a deleted skill: %+v %v", c, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		// The deleted skill still holds the category, so it cannot go.
		err = s.Tx(t.Context(), func(tx *Tx) error {
			ok, err := tx.DeleteCategory(t.Context(), "a", 1, 1)
			if ok || err != nil {
				t.Errorf("DeleteCategory of a held category: %v %v", ok, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

// Siblings at one position are listed by id. On Postgres, with statistics that
// make a sequential scan cheapest and rows rewritten so the heap order differs
// from the id order, only the explicit tie-break keeps the order.
func TestTiedSiblingsAreListedByID(t *testing.T) {
	s := postgresStore(t)
	const n = 4000
	if err := s.Tx(t.Context(), func(tx *Tx) error {
		ctx := t.Context()
		c, err := tx.InsertCategory(ctx, "a", "c")
		if err != nil {
			return err
		}
		sk, err := tx.InsertSkill(ctx, "a", Skill{Name: "s", CategoryID: c.ID, CreatedBy: "u"})
		if err != nil {
			return err
		}
		tree := make([]CardWrite, n)
		for i := range tree {
			tree[i] = CardWrite{Card: Card{Title: "t"}}
		}
		ids, err := tx.ReplaceCards(ctx, "a", sk.ID, tree)
		if err != nil {
			return err
		}
		var changed []CardWrite
		for i := 0; i < n; i += 2 {
			cd, _ := tx.GetCard(ctx, "a", ids[i])
			cd.Rev++
			changed = append(changed, CardWrite{Card: cd})
		}
		if _, err := tx.SaveCards(ctx, "a", sk.ID, changed, nil, nil); err != nil {
			return err
		}
		if _, err := tx.exec(ctx, "ANALYZE cards"); err != nil {
			return err
		}
		l, err := tx.ListCards(ctx, "a", sk.ID)
		if err != nil || len(l) != n {
			t.Fatalf("%d cards (%v)", len(l), err)
		}
		for i := range l {
			if l[i].ID != ids[i] {
				t.Fatalf("order broken at %d", i)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
