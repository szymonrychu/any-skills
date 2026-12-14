// Package storetest is the store conformance suite, run on every dialect.
package storetest

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

const (
	tenantA skills.TenantID = "a"
	tenantB skills.TenantID = "b"
)

// Run runs every case against a fresh store from open.
func Run(t *testing.T, open func(t *testing.T) *store.Store, postgres bool) {
	cases := map[string]func(*testing.T, *store.Store){
		"SpecNameUniquePerTenant":     specNameUniquePerTenant,
		"TenantScoping":               tenantScoping,
		"GuardedSpecStatus":           guardedSpecStatus,
		"SpecFieldsAndFilters":        specFieldsAndFilters,
		"DocVersionsAppendAndLatest":  docVersionsAppendAndLatest,
		"CustomDocKindsVersionApart":  customDocKindsVersionApart,
		"ApprovalsNewestFirst":        approvalsNewestFirst,
		"EventSeqIncreases":           eventSeqIncreases,
		"TaskTenantScoping":           taskTenantScoping,
		"GuardedTaskStatus":           guardedTaskStatus,
		"ListTasksFilters":            listTasksFilters,
		"EdgeDuplicateExists":         edgeDuplicateExists,
		"EdgeDuplicateKeepsTx":        edgeDuplicateKeepsTx,
		"EdgeCycleRefused":            edgeCycleRefused,
		"EdgeDeleteReportsMissing":    edgeDeleteReportsMissing,
		"EdgesTouchingBothDirections": edgesTouchingBothDirections,
		"StatusesSkipOtherTenant":     statusesSkipOtherTenant,
		"EventsFilters":               eventsFilters,
		"RAGCursorUpsert":             ragCursorUpsert,
		"CardRoundTrip":               cardRoundTrip,
		"CardListOrdered":             cardListOrdered,
		"CardReposition":              cardReposition,
		"CardDelete":                  cardDelete,
		"CardDeleteMany":              cardDeleteMany,
		"DecisionRetire":              decisionRetire,
		"BackupRoundTrip":             backupRoundTrip,
		"BackupNeedsReplace":          backupNeedsReplace,
		"BackupRejectsBadRows":        backupRejectsBadRows,
	}
	if postgres {
		cases["ConcurrentDocInsertConflicts"] = concurrentDocInsertConflicts
		cases["ConcurrentEdgeInsertsRefuseCycle"] = concurrentEdgeInsertsRefuseCycle
		cases["LockSpecSerializesCardWrites"] = lockSpecSerializesCardWrites
	}
	for name, fn := range cases {
		t.Run(name, func(t *testing.T) { fn(t, open(t)) })
	}
}

// write runs fn in a write transaction and fails the test on error.
func write(t *testing.T, s *store.Store, fn func(tx *store.Tx) error) {
	t.Helper()
	if err := s.Tx(t.Context(), fn); err != nil {
		t.Fatal(err)
	}
}

// read runs fn in a read transaction and fails the test on error.
func read(t *testing.T, s *store.Store, fn func(tx *store.Tx) error) {
	t.Helper()
	if err := s.Read(t.Context(), fn); err != nil {
		t.Fatal(err)
	}
}

func mkSpec(t *testing.T, s *store.Store, tenant skills.TenantID, name string) skills.Spec {
	t.Helper()
	var sp skills.Spec
	write(t, s, func(tx *store.Tx) (err error) {
		sp, err = tx.InsertSpec(t.Context(), tenant, skills.SpecInput{Name: name, Title: "T " + name, Labels: []string{"x"}}, "alice")
		return err
	})
	return sp
}

func specNameUniquePerTenant(t *testing.T, s *store.Store) {
	a := mkSpec(t, s, tenantA, "same")
	b := mkSpec(t, s, tenantB, "same")
	if a.Status != skills.SpecDraft || a.CreatedBy != "alice" || a.CreatedAt.IsZero() || a.ID == b.ID {
		t.Fatalf("inserted %+v and %+v", a, b)
	}
	err := s.Tx(t.Context(), func(tx *store.Tx) error {
		_, err := tx.InsertSpec(t.Context(), tenantA, skills.SpecInput{Name: "same", Title: "again"}, "bob")
		return err
	})
	if !errors.Is(err, skills.ErrExists) {
		t.Fatalf("second insert in one tenant: %v, want ErrExists", err)
	}
}

func tenantScoping(t *testing.T, s *store.Store) {
	ctx := t.Context()
	a := mkSpec(t, s, tenantA, "secret")
	write(t, s, func(tx *store.Tx) error {
		if _, err := tx.InsertDoc(ctx, tenantA, a.ID, skills.DocInput{Kind: skills.DocPlan, Body: "b"}, "alice"); err != nil {
			return err
		}
		_, err := tx.InsertApproval(ctx, tenantA, a.ID, skills.Approval{Verdict: skills.VerdictApprove, By: "alice"})
		return err
	})
	read(t, s, func(tx *store.Tx) error {
		if _, err := tx.SpecByName(ctx, tenantB, "secret"); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("SpecByName: %v", err)
		}
		if _, err := tx.SpecByID(ctx, tenantB, a.ID); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("SpecByID: %v", err)
		}
		if _, err := tx.GetDoc(ctx, tenantB, a.ID, skills.DocPlan, 0); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("GetDoc: %v", err)
		}
		if l, _ := tx.ListSpecs(ctx, tenantB, skills.SpecFilter{}); len(l) != 0 {
			t.Errorf("ListSpecs: %v", l)
		}
		if l, _ := tx.ListDocs(ctx, tenantB, a.ID, skills.DocPlan); len(l) != 0 {
			t.Errorf("ListDocs: %v", l)
		}
		if l, _ := tx.LatestDocs(ctx, tenantB, a.ID); len(l) != 0 {
			t.Errorf("LatestDocs: %v", l)
		}
		if l, _ := tx.ListApprovals(ctx, tenantB, a.ID); len(l) != 0 {
			t.Errorf("ListApprovals: %v", l)
		}
		return nil
	})
	// Writes from tenant B never reach tenant A's rows.
	err := s.Tx(ctx, func(tx *store.Tx) error {
		title := "hijacked"
		if err := tx.UpdateSpecFields(ctx, tenantB, a.ID, &title, nil); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("UpdateSpecFields: %v", err)
		}
		if ok, err := tx.SetSpecStatus(ctx, tenantB, a.ID, skills.SpecDraft, skills.SpecReview); ok || err != nil {
			t.Errorf("SetSpecStatus: %v %v", ok, err)
		}
		if _, err := tx.InsertDoc(ctx, tenantB, a.ID, skills.DocInput{Kind: skills.DocPlan}, "eve"); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("InsertDoc: %v", err)
		}
		if _, err := tx.InsertApproval(ctx, tenantB, a.ID, skills.Approval{Verdict: skills.VerdictApprove, By: "eve"}); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("InsertApproval: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	read(t, s, func(tx *store.Tx) error {
		got, err := tx.SpecByID(ctx, tenantA, a.ID)
		if err == nil && (got.Title != a.Title || got.Status != skills.SpecDraft) {
			t.Errorf("tenant A spec changed: %+v", got)
		}
		return err
	})
}

func guardedSpecStatus(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "g")
	write(t, s, func(tx *store.Tx) error {
		if ok, err := tx.SetSpecStatus(ctx, tenantA, sp.ID, skills.SpecReview, skills.SpecApproved); ok || err != nil {
			t.Errorf("from mismatch: %v %v, want false", ok, err)
		}
		if ok, err := tx.SetSpecStatus(ctx, tenantA, sp.ID, skills.SpecDraft, skills.SpecReview); !ok || err != nil {
			t.Errorf("from match: %v %v, want true", ok, err)
		}
		return nil
	})
	read(t, s, func(tx *store.Tx) error {
		got, err := tx.SpecByID(ctx, tenantA, sp.ID)
		if err == nil && got.Status != skills.SpecReview {
			t.Errorf("status %q, want review", got.Status)
		}
		return err
	})
}

func specFieldsAndFilters(t *testing.T, s *store.Store) {
	ctx := t.Context()
	b := mkSpec(t, s, tenantA, "b")
	mkSpec(t, s, tenantA, "a")
	write(t, s, func(tx *store.Tx) error {
		title, labels := "new", []string{"y"}
		if err := tx.UpdateSpecFields(ctx, tenantA, b.ID, &title, &labels); err != nil {
			return err
		}
		_, err := tx.SetSpecStatus(ctx, tenantA, b.ID, skills.SpecDraft, skills.SpecReview)
		return err
	})
	read(t, s, func(tx *store.Tx) error {
		for _, c := range []struct {
			f    skills.SpecFilter
			want []string
		}{
			{skills.SpecFilter{}, []string{"a", "b"}},
			{skills.SpecFilter{Status: skills.SpecReview}, []string{"b"}},
			{skills.SpecFilter{Label: "x"}, []string{"a"}},
			{skills.SpecFilter{Label: "y", Status: skills.SpecDraft}, nil},
		} {
			l, err := tx.ListSpecs(ctx, tenantA, c.f)
			if err != nil {
				return err
			}
			var names []string
			for _, sp := range l {
				names = append(names, sp.Name)
				if sp.Name == "b" && (sp.Title != "new" || sp.UpdatedAt.Before(sp.CreatedAt)) {
					t.Errorf("updated spec %+v", sp)
				}
			}
			if len(names) != len(c.want) || (len(names) > 0 && names[0] != c.want[0]) {
				t.Errorf("filter %+v: %v, want %v", c.f, names, c.want)
			}
		}
		return nil
	})
}

func docVersionsAppendAndLatest(t *testing.T, s *store.Store) {
	ctx := t.Context()
	ip := &skills.ImplPlan{Goal: "g", Architecture: "arch", TechStack: "go", Constraints: []string{"c1", "c2"}, ReviewFocus: []string{"r"}}
	for _, c := range []skills.DocInput{
		{Kind: skills.DocPlan, Body: "plan"},
		{Kind: skills.DocResearch, Body: "research", Topic: "topic"},
		{Kind: skills.DocImplPlan, Body: "impl", ImplPlan: ip},
		{Kind: skills.DocRetro, Body: "retro"},
		{Kind: "adr", Body: "custom"},
	} {
		t.Run(string(c.Kind), func(t *testing.T) {
			sp := mkSpec(t, s, tenantA, "d-"+string(c.Kind))
			var got skills.Document
			write(t, s, func(tx *store.Tx) (err error) {
				first := c
				first.Body, first.Note = "v1", "first"
				if _, err := tx.InsertDoc(ctx, tenantA, sp.ID, first, "alice"); err != nil {
					return err
				}
				got, err = tx.InsertDoc(ctx, tenantA, sp.ID, c, "bob")
				return err
			})
			if got.Version != 2 || got.Spec != sp.Name || got.Body != c.Body || got.CreatedBy != "bob" || got.Topic != c.Topic {
				t.Fatalf("inserted %+v", got)
			}
			if c.ImplPlan != nil && (got.ImplPlan == nil || got.ImplPlan.Goal != "g" || len(got.ImplPlan.Constraints) != 2 || got.ImplPlan.ReviewFocus[0] != "r") {
				t.Fatalf("impl plan %+v", got.ImplPlan)
			}
			read(t, s, func(tx *store.Tx) error {
				v1, err := tx.GetDoc(ctx, tenantA, sp.ID, c.Kind, 1)
				if err != nil || v1.Body != "v1" || v1.Note != "first" {
					t.Errorf("version 1: %+v %v", v1, err)
				}
				if latest, err := tx.GetDoc(ctx, tenantA, sp.ID, c.Kind, 0); err != nil || latest.Version != 2 {
					t.Errorf("latest: %+v %v", latest, err)
				}
				if _, err := tx.GetDoc(ctx, tenantA, sp.ID, c.Kind, 3); !errors.Is(err, skills.ErrNotFound) {
					t.Errorf("version 3: %v", err)
				}
				if l, err := tx.ListDocs(ctx, tenantA, sp.ID, c.Kind); err != nil || len(l) != 2 || l[0].Version != 2 {
					t.Errorf("ListDocs: %+v %v", l, err)
				}
				l, err := tx.LatestDocs(ctx, tenantA, sp.ID)
				if err != nil || len(l) != 1 || l[0].Kind != c.Kind || l[0].Version != 2 || l[0].Spec != sp.Name {
					t.Errorf("LatestDocs: %+v %v", l, err)
				}
				return nil
			})
		})
	}
}

// Custom kinds share one table but count versions per kind, and LatestDocs
// lists them after the built-in kinds by name.
func customDocKindsVersionApart(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "custom")
	other := mkSpec(t, s, tenantA, "custom-other")
	write(t, s, func(tx *store.Tx) error {
		for _, in := range []struct {
			spec skills.SpecID
			kind skills.DocKind
		}{{sp.ID, "runbook"}, {sp.ID, "adr"}, {sp.ID, "adr"}, {other.ID, "adr"}, {sp.ID, skills.DocRetro}} {
			if _, err := tx.InsertDoc(ctx, tenantA, in.spec, skills.DocInput{Kind: in.kind, Body: string(in.kind)}, "alice"); err != nil {
				return err
			}
		}
		return nil
	})
	read(t, s, func(tx *store.Tx) error {
		l, err := tx.LatestDocs(ctx, tenantA, sp.ID)
		var got []string
		for _, m := range l {
			got = append(got, fmt.Sprintf("%s v%d", m.Kind, m.Version))
		}
		if want := "retro v1, adr v2, runbook v1"; err != nil || strings.Join(got, ", ") != want {
			t.Errorf("LatestDocs = %v %v, want %s", got, err, want)
		}
		if d, err := tx.GetDoc(ctx, tenantA, other.ID, "adr", 0); err != nil || d.Version != 1 || d.Kind != "adr" {
			t.Errorf("other spec adr = %+v %v", d, err)
		}
		if _, err := tx.GetDoc(ctx, tenantA, sp.ID, "nope", 0); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("missing kind: %v", err)
		}
		if _, err := tx.GetDoc(ctx, tenantA, sp.ID, "Bad Kind", 0); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("bad kind: %v", err)
		}
		return nil
	})
}

func concurrentDocInsertConflicts(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "race")
	in := skills.DocInput{Kind: skills.DocPlan, Body: "x"}
	inserted, done := make(chan struct{}), make(chan error, 1)
	go func() {
		var once sync.Once
		release := func() { once.Do(func() { close(inserted) }) }
		defer release()
		done <- s.Tx(ctx, func(tx *store.Tx) error {
			if _, err := tx.InsertDoc(ctx, tenantA, sp.ID, in, "a"); err != nil {
				return err
			}
			release()
			// commit only once the other insert is blocked on this one's lock
			return waitForLockWaiter(ctx)
		})
	}()
	<-inserted
	err := s.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertDoc(ctx, tenantA, sp.ID, in, "b")
		return err
	})
	if first := <-done; first != nil {
		t.Fatal(first)
	}
	if !errors.Is(err, skills.ErrConflict) {
		t.Fatalf("second concurrent insert: %v, want ErrConflict", err)
	}
}

// waitForLockWaiter polls, on a separate connection, until some backend waits on a lock.
func waitForLockWaiter(ctx context.Context) error {
	db, err := sql.Open("pgx", os.Getenv("ANY_SKILLS_TEST_POSTGRES_URL"))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()").Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errors.New("no backend waited on a lock within 10s")
}

func approvalsNewestFirst(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "ap")
	var first skills.Approval
	write(t, s, func(tx *store.Tx) (err error) {
		first, err = tx.InsertApproval(ctx, tenantA, sp.ID, skills.Approval{Verdict: skills.VerdictReject, Note: "no", By: "alice"})
		if err != nil {
			return err
		}
		_, err = tx.InsertApproval(ctx, tenantA, sp.ID, skills.Approval{Verdict: skills.VerdictApprove, By: "bob",
			Versions: map[skills.DocKind]int{skills.DocPlan: 3}})
		return err
	})
	if first.ID == 0 || first.Spec != "ap" || first.At.IsZero() || first.Note != "no" {
		t.Fatalf("inserted %+v", first)
	}
	read(t, s, func(tx *store.Tx) error {
		l, err := tx.ListApprovals(ctx, tenantA, sp.ID)
		if err != nil || len(l) != 2 || l[0].Verdict != skills.VerdictApprove || l[0].Versions[skills.DocPlan] != 3 || l[1].ID != first.ID {
			t.Errorf("ListApprovals: %+v %v", l, err)
		}
		return nil
	})
}

func eventSeqIncreases(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "ev")
	var seqs []int64
	write(t, s, func(tx *store.Tx) error {
		for _, tenant := range []skills.TenantID{tenantA, tenantB, tenantA} {
			seq, err := tx.AppendEvent(ctx, tenant, sp.ID, skills.Event{Entity: sp.Ref(), Kind: skills.EvSpecCreated,
				Actor: "alice", Detail: map[string]string{"k": "v"}})
			if err != nil {
				return err
			}
			seqs = append(seqs, seq)
		}
		return nil
	})
	if seqs[0] <= 0 || seqs[1] <= seqs[0] || seqs[2] <= seqs[1] {
		t.Fatalf("seqs %v not increasing", seqs)
	}
}
