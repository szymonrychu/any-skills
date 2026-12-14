package storetest

import (
	"errors"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

func decisionRetire(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "retire")
	var a, b, c skills.Decision
	write(t, s, func(tx *store.Tx) (err error) {
		in := skills.DecisionInput{Question: "q", Options: []string{"x", "y"}, Recommended: -1, Chosen: -1, Note: "context"}
		if a, err = tx.InsertDecision(ctx, tenantA, sp.ID, 0, in, "alice"); err != nil {
			return err
		}
		if b, err = tx.InsertDecision(ctx, tenantA, sp.ID, 0, in, "alice"); err != nil {
			return err
		}
		c, err = tx.InsertDecision(ctx, tenantA, sp.ID, 0, in, "alice")
		return err
	})
	if a.ReplacedBy != 0 || a.Withdrawn || !a.Open() {
		t.Fatalf("new decision = %+v", a)
	}
	write(t, s, func(tx *store.Tx) error {
		if err := tx.RetireDecision(ctx, tenantA, a.ID, b.ID, ""); err != nil {
			return err
		}
		return tx.RetireDecision(ctx, tenantA, c.ID, 0, "no longer asked")
	})
	err := s.Tx(ctx, func(tx *store.Tx) error {
		got, err := tx.ListDecisions(ctx, tenantA, sp.ID)
		if err != nil {
			return err
		}
		if len(got) != 3 || got[0].ReplacedBy != b.ID || got[0].Withdrawn || got[0].Note != "context" || got[0].Open() {
			t.Errorf("replaced decision = %+v", got[0])
		}
		if !got[1].Open() {
			t.Errorf("untouched decision = %+v", got[1])
		}
		if !got[2].Withdrawn || got[2].ReplacedBy != 0 || got[2].Note != "no longer asked" || got[2].Open() {
			t.Errorf("withdrawn decision = %+v", got[2])
		}
		if err := tx.RetireDecision(ctx, tenantB, a.ID, 0, ""); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("retiring another tenant's decision: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
