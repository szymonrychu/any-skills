package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// CreateSpec creates a draft spec.
func (e *Engine) CreateSpec(ctx context.Context, p skills.Principal, in skills.SpecInput) (s skills.Spec, err error) {
	if err = e.allow(p, skills.RoleWrite); err != nil {
		return s, err
	}
	if err = in.Validate(); err != nil {
		return s, err
	}
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if in.ExternalRef != "" {
			old, err := tx.SpecByExternalRef(ctx, p.TenantID, in.ExternalRef)
			if err == nil {
				s = old
				return nil
			}
			if !errors.Is(err, skills.ErrNotFound) {
				return err
			}
		}
		if s, err = tx.InsertSpec(ctx, p.TenantID, in, p.Subject); err != nil {
			return err
		}
		return event(ctx, tx, p, s, skills.EvSpecCreated, nil)
	})
	return s, err
}

// ListSpecs lists the tenant's specs matching f, each with its leaf progress
// and whether it is blocked.
func (e *Engine) ListSpecs(ctx context.Context, p skills.Principal, f skills.SpecFilter) (out []skills.Spec, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		if out, err = tx.ListSpecs(ctx, p.TenantID, f); err != nil || len(out) == 0 {
			return err
		}
		return withProgress(ctx, tx, p.TenantID, out)
	})
	return out, err
}

// withProgress sets Progress and Blocked on each spec from the tenant's tasks and edges,
// loaded once instead of one tree per spec.
func withProgress(ctx context.Context, tx *store.Tx, tenant skills.TenantID, specs []skills.Spec) error {
	tasks, err := tx.ListTasks(ctx, tenant, store.TaskQuery{})
	if err != nil {
		return err
	}
	partOf, err := tx.EdgesOf(ctx, tenant, skills.RelPartOf)
	if err != nil {
		return err
	}
	dependsOn, err := tx.EdgesOf(ctx, tenant, skills.RelDependsOn)
	if err != nil {
		return err
	}
	targets := make([]skills.Ref, len(dependsOn))
	for i, e := range dependsOn {
		targets[i] = e.To
	}
	status, err := tx.Statuses(ctx, tenant, targets)
	if err != nil {
		return err
	}
	blocked := skills.BlockedBy(dependsOn, status)
	tasksOf, edgesOf, specOf := map[string][]skills.Task{}, map[string][]skills.Edge{}, map[int64]string{}
	for _, t := range tasks {
		tasksOf[t.Spec] = append(tasksOf[t.Spec], t)
		specOf[int64(t.ID)] = t.Spec
	}
	for _, e := range partOf {
		if e.From.Type == skills.NodeTask {
			edgesOf[specOf[e.From.ID]] = append(edgesOf[specOf[e.From.ID]], e)
		}
	}
	for i, s := range specs {
		pr, _ := skills.Rollup(tasksOf[s.Name], edgesOf[s.Name], blocked)
		specs[i].Progress = &pr
		specs[i].Blocked = len(blocked[s.Ref()]) > 0
	}
	return nil
}

// GetSpec returns the spec with its latest documents, approval, leaf progress
// and the unsatisfied depends_on targets of the spec.
func (e *Engine) GetSpec(ctx context.Context, p skills.Principal, ref string) (v skills.SpecView, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		if v.Spec, err = spec(ctx, tx, p.TenantID, ref); err != nil {
			return err
		}
		if v.Docs, err = tx.LatestDocs(ctx, p.TenantID, v.Spec.ID); err != nil {
			return err
		}
		if v.Trees, err = tx.CardKeys(ctx, p.TenantID, v.Spec.ID); err != nil {
			return err
		}
		tr, err := loadTree(ctx, tx, p.TenantID, v.Spec)
		if err != nil {
			return err
		}
		v.Progress, _ = skills.Rollup(tr.tasks, tr.edges, tr.blocked)
		v.BlockedBy = tr.blocked[v.Spec.Ref()]
		as, err := tx.ListApprovals(ctx, p.TenantID, v.Spec.ID)
		if len(as) > 0 {
			v.Approval = &as[0]
		}
		return err
	})
	return v, err
}

// UpdateSpec sets title and labels, then moves the status through a manual
// transition guarded on the current status.
func (e *Engine) UpdateSpec(ctx context.Context, p skills.Principal, ref string, patch skills.SpecPatch) (s skills.Spec, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if s, err = spec(ctx, tx, p.TenantID, ref); err != nil {
			return err
		}
		if patch.Title != nil || patch.Labels != nil {
			in := skills.SpecInput{Name: s.Name, Title: s.Title, Labels: s.Labels}
			if patch.Title != nil {
				in.Title = *patch.Title
			}
			if patch.Labels != nil {
				in.Labels = *patch.Labels
			}
			if err := in.Validate(); err != nil {
				return err
			}
			if err := tx.UpdateSpecFields(ctx, p.TenantID, s.ID, patch.Title, patch.Labels); err != nil {
				return err
			}
			if err := event(ctx, tx, p, s, skills.EvSpecUpdated, nil); err != nil {
				return err
			}
		}
		if patch.Status != nil {
			if err := skills.SpecTransition(s.Status, *patch.Status); err != nil {
				return err
			}
			if *patch.Status == skills.SpecReview {
				if err := publishChanged(ctx, tx, p, s); err != nil {
					return err
				}
			}
			if err := setStatus(ctx, tx, p, s, *patch.Status); err != nil {
				return err
			}
		}
		s, err = tx.SpecByID(ctx, p.TenantID, s.ID)
		return err
	})
	return s, err
}

// publishChanged publishes every non-empty card tree of s whose compiled body
// differs from the latest version of its document; an error names the tree.
func publishChanged(ctx context.Context, tx *store.Tx, p skills.Principal, s skills.Spec) error {
	keys, err := tx.CardKeys(ctx, p.TenantID, s.ID)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if _, _, err := publish(ctx, tx, p, s, k, nil, "auto publish on review", true); err != nil {
			return fmt.Errorf("publish the %s tree: %w", treeName(k), err)
		}
	}
	return nil
}

// setStatus moves s from its read status to to and records spec_status; a
// lost guarded update is skills.ErrConflict.
func setStatus(ctx context.Context, tx *store.Tx, p skills.Principal, s skills.Spec, to skills.SpecStatus) error {
	ok, err := tx.SetSpecStatus(ctx, p.TenantID, s.ID, s.Status, to)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: spec %s is no longer %s", skills.ErrConflict, s.Name, s.Status)
	}
	return event(ctx, tx, p, s, skills.EvSpecStatus, map[string]string{"from": string(s.Status), "to": string(to)})
}

// Approve decides on a spec in review: approve moves it to approved, reject
// back to draft. The approval snapshots the latest document versions.
func (e *Engine) Approve(ctx context.Context, p skills.Principal, ref string, in skills.ApprovalInput) (a skills.Approval, err error) {
	if err = e.allow(p, skills.RoleApprove); err != nil {
		return a, err
	}
	var to skills.SpecStatus
	switch in.Verdict {
	case skills.VerdictApprove:
		to = skills.SpecApproved
	case skills.VerdictReject:
		to = skills.SpecDraft
	}
	if to == "" || utf8.RuneCountInString(in.Note) > 500 {
		return a, fmt.Errorf("%w: verdict must be approve or reject and the note at most 500 characters", skills.ErrInvalid)
	}
	err = e.write(ctx, p, skills.RoleApprove, func(tx *store.Tx) error {
		s, err := spec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		if s.Status != skills.SpecReview {
			return fmt.Errorf("%w: spec %s is %s, not review", skills.ErrConflict, s.Name, s.Status)
		}
		if err := setStatus(ctx, tx, p, s, to); err != nil {
			return err
		}
		docs, err := tx.LatestDocs(ctx, p.TenantID, s.ID)
		if err != nil {
			return err
		}
		versions := map[skills.DocKind]int{}
		for _, d := range docs {
			versions[d.Kind] = max(versions[d.Kind], d.Version)
		}
		a, err = tx.InsertApproval(ctx, p.TenantID, s.ID, skills.Approval{Verdict: in.Verdict, Note: in.Note, By: p.Subject, Versions: versions})
		if err != nil {
			return err
		}
		vs, err := json.Marshal(versions)
		if err != nil {
			return err
		}
		return event(ctx, tx, p, s, skills.EvApproval, map[string]string{"verdict": string(in.Verdict), "versions": string(vs)})
	})
	return a, err
}

// ListApprovals lists the spec's decisions, newest first.
func (e *Engine) ListApprovals(ctx context.Context, p skills.Principal, ref string) (out []skills.Approval, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		s, err := spec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		out, err = tx.ListApprovals(ctx, p.TenantID, s.ID)
		return err
	})
	return out, err
}
