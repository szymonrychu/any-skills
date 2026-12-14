package storetest

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

func addCard(t *testing.T, s *store.Store, tenant skills.TenantID, spec skills.SpecID, in skills.CardInput) skills.Card {
	t.Helper()
	var c skills.Card
	write(t, s, func(tx *store.Tx) (err error) {
		c, err = tx.InsertCard(t.Context(), tenant, spec, in, "alice")
		return err
	})
	return c
}

func titles(cs []skills.Card) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Title)
	}
	return out
}

func cardRoundTrip(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "cards")
	root := addCard(t, s, tenantA, sp.ID, skills.CardInput{Kind: skills.DocResearch, Topic: "x", Title: "root", Body: "b"})
	if root.Spec != "cards" || root.Kind != skills.DocResearch || root.Topic != "x" || root.Parent != 0 || root.Body != "b" || root.CreatedBy != "alice" || root.CreatedAt.IsZero() {
		t.Errorf("inserted card = %+v", root)
	}
	title := "renamed"
	write(t, s, func(tx *store.Tx) error {
		return tx.UpdateCardFields(ctx, tenantA, root.ID, skills.CardPatch{Title: &title})
	})
	read(t, s, func(tx *store.Tx) error {
		got, err := tx.GetCard(ctx, tenantA, root.ID)
		if err != nil || got.Title != "renamed" || got.Body != "b" {
			t.Errorf("after update: %+v %v, want title renamed and body kept", got, err)
		}
		return nil
	})
	for name, call := range map[string]func(tx *store.Tx) error{
		"get": func(tx *store.Tx) error { _, err := tx.GetCard(ctx, tenantB, root.ID); return err },
		"update": func(tx *store.Tx) error {
			return tx.UpdateCardFields(ctx, tenantB, root.ID, skills.CardPatch{Title: &title})
		},
		"place": func(tx *store.Tx) error { return tx.SetCardPlace(ctx, tenantB, root.ID, 0, 1) },
	} {
		if err := s.Tx(ctx, call); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("%s from another tenant: %v, want ErrNotFound", name, err)
		}
	}
	err := s.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertCard(ctx, tenantA, 9999, skills.CardInput{Kind: skills.DocPlan, Title: "t"}, "alice")
		return err
	})
	if !errors.Is(err, skills.ErrNotFound) {
		t.Errorf("insert under missing spec: %v, want ErrNotFound", err)
	}
}

func cardListOrdered(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "tree")
	other := mkSpec(t, s, tenantA, "other")
	in := func(parent, pos int, title string) skills.CardInput {
		return skills.CardInput{Kind: skills.DocPlan, Parent: parent, Position: pos, Title: title}
	}
	root := addCard(t, s, tenantA, sp.ID, in(0, 0, "root"))
	addCard(t, s, tenantA, sp.ID, in(root.ID, 1, "b"))
	a := addCard(t, s, tenantA, sp.ID, in(root.ID, 0, "a"))
	addCard(t, s, tenantA, sp.ID, in(a.ID, 0, "a1"))
	addCard(t, s, tenantA, sp.ID, skills.CardInput{Kind: skills.DocRetro, Title: "retro root"})
	addCard(t, s, tenantA, sp.ID, skills.CardInput{Kind: skills.DocResearch, Topic: "t", Title: "research root"})
	addCard(t, s, tenantA, other.ID, in(0, 0, "other root"))
	addCard(t, s, tenantB, mkSpec(t, s, tenantB, "tree").ID, in(0, 0, "tenant b root"))
	read(t, s, func(tx *store.Tx) error {
		cs, err := tx.ListCards(ctx, tenantA, sp.ID, skills.CardKey{Kind: skills.DocPlan})
		if want := []string{"root", "a", "b", "a1"}; err != nil || !slices.Equal(titles(cs), want) {
			t.Errorf("plan tree = %v %v, want %v", titles(cs), err, want)
		}
		cs, err = tx.ListCards(ctx, tenantA, sp.ID, skills.CardKey{Kind: skills.DocResearch, Topic: "t"})
		if want := []string{"research root"}; err != nil || !slices.Equal(titles(cs), want) {
			t.Errorf("research tree = %v %v, want %v", titles(cs), err, want)
		}
		cs, err = tx.ListCards(ctx, tenantA, sp.ID, skills.CardKey{Kind: skills.DocResearch})
		if err != nil || len(cs) != 0 {
			t.Errorf("research tree without topic = %v %v, want empty", titles(cs), err)
		}
		keys, err := tx.CardKeys(ctx, tenantA, sp.ID)
		want := []skills.CardKey{{Kind: skills.DocPlan}, {Kind: skills.DocResearch, Topic: "t"}, {Kind: skills.DocRetro}}
		if err != nil || !slices.Equal(keys, want) {
			t.Errorf("card keys = %v %v, want %v", keys, err, want)
		}
		return nil
	})
}

func cardReposition(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "move")
	key := skills.CardKey{Kind: skills.DocPlan}
	in := func(parent, pos int, title string) skills.CardInput {
		return skills.CardInput{Kind: skills.DocPlan, Parent: parent, Position: pos, Title: title}
	}
	root := addCard(t, s, tenantA, sp.ID, in(0, 0, "root"))
	a := addCard(t, s, tenantA, sp.ID, in(root.ID, 0, "a"))
	addCard(t, s, tenantA, sp.ID, in(root.ID, 1, "b"))
	c := addCard(t, s, tenantA, sp.ID, in(root.ID, 2, "c"))
	// Make room at the front, then put c there; a and b shift right.
	write(t, s, func(tx *store.Tx) error {
		if err := tx.ShiftCards(ctx, tenantA, sp.ID, key, root.ID, 0, 1); err != nil {
			return err
		}
		return tx.SetCardPlace(ctx, tenantA, c.ID, root.ID, 0)
	})
	read(t, s, func(tx *store.Tx) error {
		cs, _ := tx.ListCards(ctx, tenantA, sp.ID, key)
		if want := []string{"root", "c", "a", "b"}; !slices.Equal(titles(cs), want) {
			t.Errorf("after reorder = %v, want %v", titles(cs), want)
		}
		return nil
	})
	// Reparent c under a.
	write(t, s, func(tx *store.Tx) error { return tx.SetCardPlace(ctx, tenantA, c.ID, a.ID, 0) })
	read(t, s, func(tx *store.Tx) error {
		got, err := tx.GetCard(ctx, tenantA, c.ID)
		if err != nil || got.Parent != a.ID || got.Position != 0 {
			t.Errorf("reparented card = %+v %v, want parent %d", got, err, a.ID)
		}
		return nil
	})
}

func cardDelete(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "del")
	key := skills.CardKey{Kind: skills.DocPlan}
	root := addCard(t, s, tenantA, sp.ID, skills.CardInput{Kind: skills.DocPlan, Title: "root"})
	a := addCard(t, s, tenantA, sp.ID, skills.CardInput{Kind: skills.DocPlan, Parent: root.ID, Title: "a"})
	addCard(t, s, tenantA, sp.ID, skills.CardInput{Kind: skills.DocPlan, Parent: root.ID, Position: 1, Title: "b"})
	write(t, s, func(tx *store.Tx) error {
		if n, err := tx.DeleteCards(ctx, tenantB, []int{a.ID}); n != 0 || err != nil {
			t.Errorf("delete from other tenant: %d %v, want 0", n, err)
		}
		if n, err := tx.DeleteCards(ctx, tenantA, []int{a.ID, 9999}); n != 1 || err != nil {
			t.Errorf("delete: %d %v, want 1", n, err)
		}
		return nil
	})
	read(t, s, func(tx *store.Tx) error {
		cs, _ := tx.ListCards(ctx, tenantA, sp.ID, key)
		if want := []string{"root", "b"}; !slices.Equal(titles(cs), want) {
			t.Errorf("after delete = %v, want %v", titles(cs), want)
		}
		return nil
	})
}

func cardDeleteMany(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "delmany")
	key := skills.CardKey{Kind: skills.DocPlan}
	root := addCard(t, s, tenantA, sp.ID, skills.CardInput{Kind: skills.DocPlan, Title: "root"})
	a := addCard(t, s, tenantA, sp.ID, skills.CardInput{Kind: skills.DocPlan, Parent: root.ID, Title: "a"})
	// Padding sits between the real ids so the second one lands in a later chunk.
	ids := []int{a.ID}
	for i := 0; i < 2500; i++ {
		ids = append(ids, 1_000_000+i)
	}
	ids = append(ids, root.ID)
	write(t, s, func(tx *store.Tx) error {
		if n, err := tx.DeleteCards(ctx, tenantA, ids); n != 2 || err != nil {
			t.Errorf("delete many: %d %v, want 2", n, err)
		}
		return nil
	})
	read(t, s, func(tx *store.Tx) error {
		if cs, _ := tx.ListCards(ctx, tenantA, sp.ID, key); len(cs) != 0 {
			t.Errorf("after delete = %v, want none", titles(cs))
		}
		return nil
	})
}

// lockSpecSerializesCardWrites: two transactions that each lock the spec, then
// add a root only when the tree is empty, end with one root.
func lockSpecSerializesCardWrites(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "lock")
	key := skills.CardKey{Kind: skills.DocPlan}
	addRoot := func(tx *store.Tx) error {
		if err := tx.LockSpec(ctx, tenantA, sp.ID); err != nil {
			return err
		}
		cards, err := tx.ListCards(ctx, tenantA, sp.ID, key)
		if err != nil || len(cards) > 0 {
			return err
		}
		_, err = tx.InsertCard(ctx, tenantA, sp.ID, skills.CardInput{Kind: skills.DocPlan, Title: "root"}, "a")
		return err
	}
	locked, done := make(chan struct{}), make(chan error, 1)
	go func() {
		var once sync.Once
		release := func() { once.Do(func() { close(locked) }) }
		defer release()
		done <- s.Tx(ctx, func(tx *store.Tx) error {
			if err := tx.LockSpec(ctx, tenantA, sp.ID); err != nil {
				return err
			}
			release()
			// read the empty tree only once the second writer waits on the lock
			if err := waitForLockWaiter(ctx); err != nil {
				return err
			}
			return addRoot(tx)
		})
	}()
	<-locked
	if err := s.Tx(ctx, addRoot); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	read(t, s, func(tx *store.Tx) error {
		cards, err := tx.ListCards(ctx, tenantA, sp.ID, key)
		if err != nil || len(cards) != 1 {
			t.Errorf("cards %v %v, want one root", titles(cards), err)
		}
		return nil
	})
}
