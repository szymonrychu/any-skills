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
