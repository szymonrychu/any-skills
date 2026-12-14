package storetest

import (
	"slices"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

func eventsFilters(t *testing.T, s *store.Store) {
	ctx := t.Context()
	one, two := mkSpec(t, s, tenantA, "one"), mkSpec(t, s, tenantA, "two")
	other := mkSpec(t, s, tenantB, "other")
	tk := mkTask(t, s, tenantA, one.ID, skills.TaskInput{Title: "t"})
	appendEv := func(tenant skills.TenantID, spec skills.SpecID, entity skills.Ref, kind skills.EventKind) {
		write(t, s, func(tx *store.Tx) error {
			_, err := tx.AppendEvent(ctx, tenant, spec, skills.Event{Entity: entity, Kind: kind, Actor: "alice",
				Detail: map[string]string{"k": string(kind)}})
			return err
		})
	}
	appendEv(tenantA, one.ID, one.Ref(), skills.EvSpecCreated)
	appendEv(tenantB, other.ID, other.Ref(), skills.EvSpecCreated)
	appendEv(tenantA, one.ID, tk.Ref(), skills.EvTaskCreated)
	appendEv(tenantA, two.ID, two.Ref(), skills.EvSpecCreated)

	var all []skills.Event
	read(t, s, func(tx *store.Tx) (err error) {
		all, err = tx.Events(ctx, tenantA, store.EventQuery{})
		return err
	})
	if len(all) != 3 || all[0].Spec != "one" || all[0].Kind != skills.EvSpecCreated || all[0].Detail["k"] != "spec_created" ||
		all[0].Actor != "alice" || all[0].At.IsZero() || all[1].Entity != tk.Ref() || all[2].Spec != "two" ||
		all[0].Seq >= all[1].Seq || all[1].Seq >= all[2].Seq {
		t.Fatalf("all events: %+v", all)
	}
	seqs := func(l []skills.Event) (out []int64) {
		for _, e := range l {
			out = append(out, e.Seq)
		}
		return out
	}
	read(t, s, func(tx *store.Tx) error {
		for name, tc := range map[string]struct {
			q    store.EventQuery
			want []int64
		}{
			"after": {store.EventQuery{After: all[0].Seq}, []int64{all[1].Seq, all[2].Seq}},
			"limit": {store.EventQuery{Limit: 2}, []int64{all[0].Seq, all[1].Seq}},
			"spec":  {store.EventQuery{SpecID: one.ID}, []int64{all[0].Seq, all[1].Seq}},
			"task":  {store.EventQuery{Task: tk.ID}, []int64{all[1].Seq}},
		} {
			l, err := tx.Events(ctx, tenantA, tc.q)
			if err != nil {
				return err
			}
			if got := seqs(l); !slices.Equal(got, tc.want) {
				t.Errorf("%s: %v, want %v", name, got, tc.want)
			}
		}
		return nil
	})
}

func ragCursorUpsert(t *testing.T, s *store.Store) {
	ctx := t.Context()
	write(t, s, func(tx *store.Tx) error {
		if seq, err := tx.RAGCursor(ctx, tenantA); seq != 0 || err != nil {
			t.Errorf("unset cursor: %d %v, want 0", seq, err)
		}
		if err := tx.SetRAGCursor(ctx, tenantA, 5); err != nil {
			return err
		}
		if err := tx.SetRAGCursor(ctx, tenantA, 9); err != nil {
			return err
		}
		return tx.SetRAGCursor(ctx, tenantB, 1)
	})
	read(t, s, func(tx *store.Tx) error {
		if seq, err := tx.RAGCursor(ctx, tenantA); seq != 9 || err != nil {
			t.Errorf("cursor A: %d %v, want 9", seq, err)
		}
		if seq, err := tx.RAGCursor(ctx, tenantB); seq != 1 || err != nil {
			t.Errorf("cursor B: %d %v, want 1", seq, err)
		}
		return nil
	})
}
