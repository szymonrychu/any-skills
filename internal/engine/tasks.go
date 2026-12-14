package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// CreateTask adds a todo task to a non-archived spec; PartOf links it to a
// parent task of the same spec in the same transaction.
func (e *Engine) CreateTask(ctx context.Context, p skills.Principal, in skills.TaskInput) (t skills.Task, err error) {
	if err = e.allow(p, skills.RoleWrite); err != nil {
		return t, err
	}
	if err = in.Validate(); err != nil {
		return t, err
	}
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		s, err := writableSpec(ctx, tx, p.TenantID, in.Spec)
		if err != nil {
			return err
		}
		t, _, err = createTask(ctx, tx, p, s, in)
		return err
	})
	return t, err
}

// createTask inserts one task of s, with its part_of edge when in.PartOf is
// set and its imported initial status. A task already holding in.ExternalRef
// is returned as it is (created false); in another spec it is a conflict.
func createTask(ctx context.Context, tx *store.Tx, p skills.Principal, s skills.Spec, in skills.TaskInput) (skills.Task, bool, error) {
	if in.ExternalRef != "" {
		old, err := tx.TaskByExternalRef(ctx, p.TenantID, in.ExternalRef)
		switch {
		case err == nil && old.Spec != s.Name:
			return old, false, fmt.Errorf("%w: external_ref %s is task %s of spec %s", skills.ErrConflict, in.ExternalRef, old.Ref(), old.Spec)
		case err == nil:
			return old, false, nil
		case !errors.Is(err, skills.ErrNotFound):
			return old, false, err
		}
	}
	parent := skills.Ref{Type: skills.NodeTask, ID: int64(in.PartOf)}
	if in.PartOf != 0 {
		pt, err := tx.GetTask(ctx, p.TenantID, in.PartOf)
		if errors.Is(err, skills.ErrNotFound) || err == nil && pt.Spec != s.Name {
			return skills.Task{}, false, fmt.Errorf("%w: part_of %s must be a task of spec %s", skills.ErrInvalid, parent, s.Name)
		}
		if err != nil {
			return skills.Task{}, false, err
		}
	}
	t, err := tx.InsertTask(ctx, p.TenantID, s.ID, in, p.Subject)
	if err != nil {
		return t, false, err
	}
	if err := record(ctx, tx, p, s.ID, t.Ref(), skills.EvTaskCreated, nil); err != nil {
		return t, false, err
	}
	if in.Status != "" && in.Status != skills.TaskTodo {
		if _, err := tx.SetTaskStatus(ctx, p.TenantID, t.ID, skills.TaskTodo, in.Status); err != nil {
			return t, false, err
		}
		if err := record(ctx, tx, p, s.ID, t.Ref(), skills.EvTaskStatus, map[string]string{"from": string(skills.TaskTodo), "to": string(in.Status), "imported": "true"}); err != nil {
			return t, false, err
		}
		t.Status = in.Status
	}
	if in.PartOf == 0 {
		return t, true, nil
	}
	return t, true, insertEdge(ctx, tx, p, s.ID, skills.Edge{From: t.Ref(), Relation: skills.RelPartOf, To: parent})
}

// CreateTaskTree adds nested tasks under partOf (0 for top level) in one
// transaction: all or nothing. Children get part_of their parent; depends_on
// names a key of this call or an existing T-<id> / S-<id>. It returns the new
// tasks depth first.
func (e *Engine) CreateTaskTree(ctx context.Context, p skills.Principal, ref string, partOf skills.TaskID, nodes []skills.TaskNode) (out []skills.Task, err error) {
	if err = e.allow(p, skills.RoleWrite); err != nil {
		return nil, err
	}
	if err = skills.ValidateTaskTree(nodes); err != nil {
		return nil, err
	}
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		s, err := writableSpec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		keys := map[string]skills.Ref{}
		type dep struct {
			from skills.Ref
			to   string
		}
		var deps []dep
		var insert func(parent skills.TaskID, nodes []skills.TaskNode) error
		insert = func(parent skills.TaskID, nodes []skills.TaskNode) error {
			for _, n := range nodes {
				t, _, err := createTask(ctx, tx, p, s, skills.TaskInput{Spec: s.Name, Title: n.Title, Body: n.Body, Kind: n.Kind, Assignee: n.Assignee, PartOf: parent,
					Labels: n.Labels, ExternalRef: n.ExternalRef, Status: n.Status})
				if err != nil {
					return err
				}
				out = append(out, t)
				if n.Key != "" {
					keys[n.Key] = t.Ref()
				}
				for _, d := range n.DependsOn {
					deps = append(deps, dep{t.Ref(), d})
				}
				if err := insert(t.ID, n.Children); err != nil {
					return err
				}
			}
			return nil
		}
		if err := insert(partOf, nodes); err != nil {
			return err
		}
		for _, d := range deps {
			to, ok := keys[d.to]
			if !ok {
				if to, err = skills.ParseRef(d.to); err != nil {
					return fmt.Errorf("%w: depends_on %q is neither a key of this call nor S-<id> / T-<id>", skills.ErrInvalid, d.to)
				}
				if _, err := nodeSpec(ctx, tx, p.TenantID, to); err != nil {
					return err
				}
			}
			// A re-run import finds the edges of its existing tasks in place.
			if err := insertEdge(ctx, tx, p, s.ID, skills.Edge{From: d.from, Relation: skills.RelDependsOn, To: to}); err != nil && !errors.Is(err, skills.ErrExists) {
				return err
			}
		}
		out, err = withBlocked(ctx, tx, p.TenantID, out)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetTask returns the task with Blocked derived.
func (e *Engine) GetTask(ctx context.Context, p skills.Principal, id skills.TaskID) (t skills.Task, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		t, err = getTask(ctx, tx, p.TenantID, id)
		return err
	})
	return t, err
}

// getTask returns the task with Blocked derived.
func getTask(ctx context.Context, tx *store.Tx, tenant skills.TenantID, id skills.TaskID) (skills.Task, error) {
	t, err := tx.GetTask(ctx, tenant, id)
	if err != nil {
		return t, err
	}
	ts, err := withBlocked(ctx, tx, tenant, []skills.Task{t})
	return ts[0], err
}

// UpdateTask sets title, body and assignee, then moves the status through a
// guarded transition; an archived spec is skills.ErrConflict. The first task started moves an approved spec to in_progress.
func (e *Engine) UpdateTask(ctx context.Context, p skills.Principal, id skills.TaskID, patch skills.TaskPatch) (t skills.Task, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if t, err = tx.GetTask(ctx, p.TenantID, id); err != nil {
			return err
		}
		s, err := tx.SpecByName(ctx, p.TenantID, t.Spec)
		if err != nil {
			return err
		}
		if err := writable(s); err != nil {
			return err
		}
		if patch.Title != nil || patch.Body != nil || patch.Assignee != nil || patch.Labels != nil {
			in := skills.TaskInput{Title: t.Title, Body: t.Body}
			if patch.Labels != nil {
				in.Labels = *patch.Labels
			}
			if patch.Title != nil {
				in.Title = *patch.Title
			}
			if patch.Body != nil {
				in.Body = *patch.Body
			}
			if err := in.Validate(); err != nil {
				return err
			}
			if err := tx.UpdateTaskFields(ctx, p.TenantID, id, patch.Title, patch.Body, patch.Assignee, patch.Labels); err != nil {
				return err
			}
			if err := record(ctx, tx, p, s.ID, t.Ref(), skills.EvTaskUpdated, nil); err != nil {
				return err
			}
		}
		if patch.Status != nil {
			if err := setTaskStatus(ctx, tx, p, s, t, *patch.Status); err != nil {
				return err
			}
		}
		t, err = getTask(ctx, tx, p.TenantID, id)
		return err
	})
	return t, err
}

// setTaskStatus moves t to to with task_status; starting a task of an approved
// spec also moves the spec to in_progress, where a lost race is not an error.
func setTaskStatus(ctx context.Context, tx *store.Tx, p skills.Principal, s skills.Spec, t skills.Task, to skills.TaskStatus) error {
	if err := skills.TaskTransition(t.Status, to); err != nil {
		return err
	}
	ok, err := tx.SetTaskStatus(ctx, p.TenantID, t.ID, t.Status, to)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: task %s is no longer %s", skills.ErrConflict, t.Ref(), t.Status)
	}
	if err := record(ctx, tx, p, s.ID, t.Ref(), skills.EvTaskStatus, map[string]string{"from": string(t.Status), "to": string(to)}); err != nil {
		return err
	}
	if to != skills.TaskInProgress || s.Status != skills.SpecApproved {
		return nil
	}
	if ok, err = tx.SetSpecStatus(ctx, p.TenantID, s.ID, skills.SpecApproved, skills.SpecInProgress); err != nil || !ok {
		return err
	}
	return event(ctx, tx, p, s, skills.EvSpecStatus, map[string]string{"from": string(skills.SpecApproved), "to": string(skills.SpecInProgress)})
}

// ListTasks lists the tenant's tasks matching f, Blocked derived and filtered last.
func (e *Engine) ListTasks(ctx context.Context, p skills.Principal, f skills.TaskFilter) (out []skills.Task, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		q := store.TaskQuery{Status: f.Status, Assignee: f.Assignee, Label: f.Label}
		if f.Spec != "" {
			s, err := spec(ctx, tx, p.TenantID, f.Spec)
			if err != nil {
				return err
			}
			q.SpecID = s.ID
		}
		if out, err = tx.ListTasks(ctx, p.TenantID, q); err != nil {
			return err
		}
		out, err = withBlocked(ctx, tx, p.TenantID, out)
		return err
	})
	if err != nil || f.Blocked == nil {
		return out, err
	}
	kept := out[:0]
	for _, t := range out {
		if t.Blocked == *f.Blocked {
			kept = append(kept, t)
		}
	}
	return kept, nil
}
