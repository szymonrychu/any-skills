package storetest

import (
	"errors"
	"slices"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

func mkTask(t *testing.T, s *store.Store, tenant skills.TenantID, spec skills.SpecID, in skills.TaskInput) skills.Task {
	t.Helper()
	var task skills.Task
	write(t, s, func(tx *store.Tx) (err error) {
		task, err = tx.InsertTask(t.Context(), tenant, spec, in, "alice")
		return err
	})
	return task
}

func taskTenantScoping(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "tasks")
	task := mkTask(t, s, tenantA, sp.ID, skills.TaskInput{Title: "t", Body: "b", Assignee: "bob"})
	if task.Spec != "tasks" || task.Kind != skills.KindTask || task.Status != skills.TaskTodo || task.CreatedBy != "alice" || task.CreatedAt.IsZero() {
		t.Fatalf("inserted %+v", task)
	}
	err := s.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.InsertTask(ctx, tenantB, sp.ID, skills.TaskInput{Title: "x"}, "eve"); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("InsertTask into other tenant's spec: %v", err)
		}
		if _, err := tx.GetTask(ctx, tenantB, task.ID); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("GetTask: %v", err)
		}
		if l, _ := tx.ListTasks(ctx, tenantB, store.TaskQuery{}); len(l) != 0 {
			t.Errorf("ListTasks: %v", l)
		}
		title := "hijacked"
		if err := tx.UpdateTaskFields(ctx, tenantB, task.ID, &title, nil, nil, nil); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("UpdateTaskFields: %v", err)
		}
		if ok, err := tx.SetTaskStatus(ctx, tenantB, task.ID, skills.TaskTodo, skills.TaskDone); ok || err != nil {
			t.Errorf("SetTaskStatus: %v %v", ok, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	read(t, s, func(tx *store.Tx) error {
		got, err := tx.GetTask(ctx, tenantA, task.ID)
		if err == nil && (got.Title != "t" || got.Status != skills.TaskTodo) {
			t.Errorf("tenant A task changed: %+v", got)
		}
		return err
	})
}

func guardedTaskStatus(t *testing.T, s *store.Store) {
	ctx := t.Context()
	sp := mkSpec(t, s, tenantA, "g")
	task := mkTask(t, s, tenantA, sp.ID, skills.TaskInput{Title: "t"})
	write(t, s, func(tx *store.Tx) error {
		if ok, err := tx.SetTaskStatus(ctx, tenantA, task.ID, skills.TaskReview, skills.TaskDone); ok || err != nil {
			t.Errorf("from mismatch: %v %v, want false", ok, err)
		}
		if ok, err := tx.SetTaskStatus(ctx, tenantA, task.ID, skills.TaskTodo, skills.TaskInProgress); !ok || err != nil {
			t.Errorf("from match: %v %v, want true", ok, err)
		}
		body := "new body"
		return tx.UpdateTaskFields(ctx, tenantA, task.ID, nil, &body, nil, nil)
	})
	read(t, s, func(tx *store.Tx) error {
		got, err := tx.GetTask(ctx, tenantA, task.ID)
		if err == nil && (got.Status != skills.TaskInProgress || got.Body != "new body" || got.Title != "t") {
			t.Errorf("task %+v, want in_progress with the new body", got)
		}
		return err
	})
}

func listTasksFilters(t *testing.T, s *store.Store) {
	ctx := t.Context()
	one, two := mkSpec(t, s, tenantA, "one"), mkSpec(t, s, tenantA, "two")
	a := mkTask(t, s, tenantA, one.ID, skills.TaskInput{Title: "a", Assignee: "bob"})
	b := mkTask(t, s, tenantA, one.ID, skills.TaskInput{Title: "b", Kind: skills.KindBlocker})
	c := mkTask(t, s, tenantA, two.ID, skills.TaskInput{Title: "c", Assignee: "bob"})
	write(t, s, func(tx *store.Tx) error {
		_, err := tx.SetTaskStatus(ctx, tenantA, c.ID, skills.TaskTodo, skills.TaskInProgress)
		return err
	})
	if b.Kind != skills.KindBlocker {
		t.Fatalf("blocker kind %q", b.Kind)
	}
	read(t, s, func(tx *store.Tx) error {
		for _, tc := range []struct {
			q    store.TaskQuery
			want []skills.TaskID
		}{
			{store.TaskQuery{}, []skills.TaskID{a.ID, b.ID, c.ID}},
			{store.TaskQuery{SpecID: one.ID}, []skills.TaskID{a.ID, b.ID}},
			{store.TaskQuery{Status: skills.TaskInProgress}, []skills.TaskID{c.ID}},
			{store.TaskQuery{Assignee: "bob"}, []skills.TaskID{a.ID, c.ID}},
			{store.TaskQuery{SpecID: one.ID, Assignee: "bob", Status: skills.TaskTodo}, []skills.TaskID{a.ID}},
			{store.TaskQuery{SpecID: two.ID, Status: skills.TaskTodo}, nil},
		} {
			l, err := tx.ListTasks(ctx, tenantA, tc.q)
			if err != nil {
				return err
			}
			var ids []skills.TaskID
			for _, task := range l {
				ids = append(ids, task.ID)
			}
			if !slices.Equal(ids, tc.want) {
				t.Errorf("query %+v: %v, want %v", tc.q, ids, tc.want)
			}
		}
		return nil
	})
}
