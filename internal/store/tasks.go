package store

import (
	"context"
	"slices"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// TaskQuery narrows ListTasks; zero values mean any.
type TaskQuery struct {
	SpecID   sdd.SpecID
	Status   sdd.TaskStatus
	Assignee string
	Label    string
}

const taskSelect = `SELECT t.id, s.name, t.title, t.body, t.kind, t.status, t.assignee, t.labels, t.external_ref, t.created_by, t.created_at, t.updated_at
	FROM tasks t JOIN specs s ON s.tenant_id = t.tenant_id AND s.id = t.spec_id WHERE t.tenant_id = ?`

func scanTask(r scanner) (sdd.Task, error) {
	var t sdd.Task
	err := r.Scan(&t.ID, &t.Spec, &t.Title, &t.Body, &t.Kind, &t.Status, &t.Assignee, strList{&t.Labels}, &t.ExternalRef, &t.CreatedBy, ts{&t.CreatedAt}, ts{&t.UpdatedAt})
	return t, err
}

// InsertTask creates a todo task (in.Kind "" is a plain task) in the spec;
// a missing spec is sdd.ErrNotFound. in.Spec and in.PartOf are the engine's.
func (tx *Tx) InsertTask(ctx context.Context, t sdd.TenantID, spec sdd.SpecID, in sdd.TaskInput, by string) (sdd.Task, error) {
	if in.Kind == "" {
		in.Kind = sdd.KindTask
	}
	var id sdd.TaskID
	err := tx.row(ctx, `INSERT INTO tasks (tenant_id, spec_id, title, body, kind, assignee, labels, external_ref, created_by)
		SELECT s.tenant_id, s.id, ?, ?, ?, ?, ?, ?, ? FROM specs s WHERE s.tenant_id = ? AND s.id = ? RETURNING id`,
		in.Title, in.Body, in.Kind, in.Assignee, strList{&in.Labels}, in.ExternalRef, by, t, spec).Scan(&id)
	if isUnique(err) {
		return sdd.Task{}, sdd.Exists("task with external_ref %s", in.ExternalRef)
	}
	if err != nil {
		return sdd.Task{}, notFound(err, sdd.ErrNotFound)
	}
	return tx.GetTask(ctx, t, id)
}

// GetTask returns the task with id, else sdd.ErrNotFound.
func (tx *Tx) GetTask(ctx context.Context, t sdd.TenantID, id sdd.TaskID) (sdd.Task, error) {
	task, err := scanTask(tx.row(ctx, taskSelect+` AND t.id = ?`, t, id))
	return task, notFound(err, sdd.NotFound("task T-%d", id))
}

// TaskByExternalRef returns the task holding ref, else sdd.ErrNotFound.
func (tx *Tx) TaskByExternalRef(ctx context.Context, t sdd.TenantID, ref string) (sdd.Task, error) {
	task, err := scanTask(tx.row(ctx, taskSelect+` AND t.external_ref = ? AND t.external_ref <> ''`, t, ref))
	return task, notFound(err, sdd.NotFound("task with external_ref %s", ref))
}

// ListTasks returns the tenant's tasks matching q, ordered by id.
func (tx *Tx) ListTasks(ctx context.Context, t sdd.TenantID, q TaskQuery) ([]sdd.Task, error) {
	tasks, err := collect(ctx, tx, scanTask, taskSelect+` AND (? = 0 OR t.spec_id = ?) AND (? = '' OR t.status = ?)
		AND (? = '' OR t.assignee = ?) ORDER BY t.id`, t, q.SpecID, q.SpecID, q.Status, q.Status, q.Assignee, q.Assignee)
	if q.Label == "" || err != nil {
		return tasks, err
	}
	return slices.DeleteFunc(tasks, func(task sdd.Task) bool { return !slices.Contains(task.Labels, q.Label) }), nil
}

// UpdateTaskFields sets the non-nil fields; a missing task is sdd.ErrNotFound.
func (tx *Tx) UpdateTaskFields(ctx context.Context, t sdd.TenantID, id sdd.TaskID, title, body, assignee *string, labels *[]string) error {
	q, args := `UPDATE tasks SET updated_at = {now}`, []any{}
	if labels != nil {
		q, args = q+`, labels = ?`, append(args, strList{labels})
	}
	for _, f := range []struct {
		col string
		v   *string
	}{{"title", title}, {"body", body}, {"assignee", assignee}} {
		if f.v != nil {
			q, args = q+`, `+f.col+` = ?`, append(args, *f.v)
		}
	}
	n, err := tx.exec(ctx, q+` WHERE tenant_id = ? AND id = ?`, append(args, t, id)...)
	if err == nil && n == 0 {
		return sdd.ErrNotFound
	}
	return err
}

// SetTaskStatus moves the task from one status to another; false when the
// task is missing or no longer in from (the guarded update lost).
func (tx *Tx) SetTaskStatus(ctx context.Context, t sdd.TenantID, id sdd.TaskID, from, to sdd.TaskStatus) (bool, error) {
	n, err := tx.exec(ctx, `UPDATE tasks SET status = ?, updated_at = {now}
		WHERE tenant_id = ? AND id = ? AND status = ?`, to, t, id, from)
	return n == 1, err
}
