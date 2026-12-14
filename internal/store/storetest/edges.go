package storetest

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

func task(id skills.TaskID) skills.Ref { return skills.Ref{Type: skills.NodeTask, ID: int64(id)} }

func dependsOn(from, to skills.Ref) skills.Edge {
	return skills.Edge{From: from, Relation: skills.RelDependsOn, To: to}
}

func addEdge(t *testing.T, s *store.Store, tenant skills.TenantID, e skills.Edge) {
	t.Helper()
	write(t, s, func(tx *store.Tx) error { return tx.InsertEdge(t.Context(), tenant, e, "alice") })
}

func edgeDuplicateExists(t *testing.T, s *store.Store) {
	e := dependsOn(task(1), task(2))
	addEdge(t, s, tenantA, e)
	addEdge(t, s, tenantB, e) // the same edge in another tenant is another row
	err := s.Tx(t.Context(), func(tx *store.Tx) error { return tx.InsertEdge(t.Context(), tenantA, e, "bob") })
	if !errors.Is(err, skills.ErrExists) {
		t.Fatalf("duplicate edge: %v, want ErrExists", err)
	}
}

// edgeDuplicateKeepsTx: a duplicate insert reports ErrExists and leaves the
// transaction usable, so callers that ignore ErrExists (re-run imports) go on.
func edgeDuplicateKeepsTx(t *testing.T, s *store.Store) {
	e := dependsOn(task(1), task(2))
	write(t, s, func(tx *store.Tx) error {
		ctx := t.Context()
		if err := tx.InsertEdge(ctx, tenantA, e, "alice"); err != nil {
			return err
		}
		if err := tx.InsertEdge(ctx, tenantA, e, "alice"); !errors.Is(err, skills.ErrExists) {
			t.Fatalf("duplicate edge: %v, want ErrExists", err)
		}
		return tx.InsertEdge(ctx, tenantA, dependsOn(task(2), task(3)), "alice")
	})
}

func edgeCycleRefused(t *testing.T, s *store.Store) {
	addEdge(t, s, tenantA, dependsOn(task(1), task(2)))
	addEdge(t, s, tenantA, dependsOn(task(2), task(3)))
	addEdge(t, s, tenantB, dependsOn(task(3), task(1))) // other tenant: no cycle in A
	for _, e := range []skills.Edge{dependsOn(task(3), task(1)), dependsOn(task(1), task(1))} {
		err := s.Tx(t.Context(), func(tx *store.Tx) error { return tx.InsertEdge(t.Context(), tenantA, e, "bob") })
		if !errors.Is(err, skills.ErrConflict) {
			t.Errorf("cycle %v: %v, want ErrConflict", e, err)
		}
	}
	// part_of is a separate relation: the reverse part_of edge is no cycle.
	addEdge(t, s, tenantA, skills.Edge{From: task(3), Relation: skills.RelPartOf, To: task(1)})
}

func edgeDeleteReportsMissing(t *testing.T, s *store.Store) {
	ctx := t.Context()
	e := dependsOn(task(1), task(2))
	addEdge(t, s, tenantA, e)
	write(t, s, func(tx *store.Tx) error {
		if ok, err := tx.DeleteEdge(ctx, tenantB, e); ok || err != nil {
			t.Errorf("delete from other tenant: %v %v, want false", ok, err)
		}
		if ok, err := tx.DeleteEdge(ctx, tenantA, e); !ok || err != nil {
			t.Errorf("delete: %v %v, want true", ok, err)
		}
		if ok, err := tx.DeleteEdge(ctx, tenantA, e); ok || err != nil {
			t.Errorf("delete again: %v %v, want false", ok, err)
		}
		return nil
	})
}

func edgesTouchingBothDirections(t *testing.T, s *store.Store) {
	ctx := t.Context()
	spec := skills.Ref{Type: skills.NodeSpec, ID: 1}
	in, out := dependsOn(task(1), task(2)), dependsOn(task(2), spec)
	part, far := skills.Edge{From: task(3), Relation: skills.RelPartOf, To: task(2)}, dependsOn(task(4), task(5))
	for _, e := range []skills.Edge{in, out, part, far} {
		addEdge(t, s, tenantA, e)
	}
	addEdge(t, s, tenantB, dependsOn(task(6), task(2)))
	read(t, s, func(tx *store.Tx) error {
		got, err := tx.EdgesTouching(ctx, tenantA, []skills.Ref{task(2)})
		if err != nil {
			return err
		}
		if len(got) != 3 || !hasEdges(got, in, out, part) {
			t.Errorf("EdgesTouching T-2: %v, want %v %v %v", got, in, out, part)
		}
		if got, err := tx.EdgesTouching(ctx, tenantA, []skills.Ref{spec, task(5)}); err != nil || len(got) != 2 || !hasEdges(got, out, far) {
			t.Errorf("EdgesTouching S-1, T-5: %v %v", got, err)
		}
		if got, err := tx.EdgesTouching(ctx, tenantA, nil); err != nil || len(got) != 0 {
			t.Errorf("EdgesTouching none: %v %v", got, err)
		}
		if got, err := tx.EdgesOf(ctx, tenantA, skills.RelPartOf); err != nil || len(got) != 1 || got[0] != part {
			t.Errorf("EdgesOf part_of: %v %v", got, err)
		}
		return nil
	})
}

func hasEdges(got []skills.Edge, want ...skills.Edge) bool {
	for _, w := range want {
		if !slices.Contains(got, w) {
			return false
		}
	}
	return true
}

func statusesSkipOtherTenant(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sa, sb := mkSpec(t, s, tenantA, "sa"), mkSpec(t, s, tenantB, "sb")
	ta := mkTask(t, s, tenantA, sa.ID, skills.TaskInput{Title: "ta"})
	tb := mkTask(t, s, tenantB, sb.ID, skills.TaskInput{Title: "tb"})
	write(t, s, func(tx *store.Tx) error {
		_, err := tx.SetTaskStatus(ctx, tenantA, ta.ID, skills.TaskTodo, skills.TaskDropped)
		return err
	})
	refs := []skills.Ref{sa.Ref(), sb.Ref(), ta.Ref(), tb.Ref(), task(999)}
	read(t, s, func(tx *store.Tx) error {
		st, err := tx.Statuses(ctx, tenantA, refs)
		if err != nil {
			return err
		}
		if len(st) != 2 || st[sa.Ref()] != string(skills.SpecDraft) || st[ta.Ref()] != string(skills.TaskDropped) {
			t.Errorf("Statuses: %v", st)
		}
		ti, err := tx.Titles(ctx, tenantA, refs)
		if err != nil {
			return err
		}
		if len(ti) != 2 || ti[sa.Ref()] != "T sa" || ti[ta.Ref()] != "ta" {
			t.Errorf("Titles: %v", ti)
		}
		return nil
	})
}

func concurrentEdgeInsertsRefuseCycle(t *testing.T, s *store.Store) {
	ctx := t.Context()
	inserted, done := make(chan struct{}), make(chan error, 1)
	go func() {
		var once sync.Once
		release := func() { once.Do(func() { close(inserted) }) }
		defer release()
		done <- s.Tx(ctx, func(tx *store.Tx) error {
			if err := tx.InsertEdge(ctx, tenantA, dependsOn(task(1), task(2)), "a"); err != nil {
				return err
			}
			release()
			// commit only once the reverse insert is blocked on this one's lock
			return waitForLockWaiter(ctx)
		})
	}()
	<-inserted
	err := s.Tx(ctx, func(tx *store.Tx) error { return tx.InsertEdge(ctx, tenantA, dependsOn(task(2), task(1)), "b") })
	if first := <-done; first != nil {
		t.Fatal(first)
	}
	if !errors.Is(err, skills.ErrConflict) {
		t.Fatalf("concurrent reverse edge: %v, want ErrConflict", err)
	}
}
