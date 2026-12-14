package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/szymonrychu/any-sdd/internal/sdd"
	"github.com/szymonrychu/any-sdd/internal/store"
)

// CreateSpec creates a draft spec.
func (e *Engine) CreateSpec(ctx context.Context, p sdd.Principal, in sdd.SpecInput) (s sdd.Spec, err error) {
	if err = e.allow(p, sdd.RoleWrite); err != nil {
		return s, err
	}
	if err = in.Validate(); err != nil {
		return s, err
	}
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		if in.ExternalRef != "" {
			old, err := tx.SpecByExternalRef(ctx, p.TenantID, in.ExternalRef)
			if err == nil {
				s = old
				return nil
			}
			if !errors.Is(err, sdd.ErrNotFound) {
				return err
			}
		}
		if s, err = tx.InsertSpec(ctx, p.TenantID, in, p.Subject); err != nil {
			return err
		}
		return event(ctx, tx, p, s, sdd.EvSpecCreated, nil)
	})
	return s, err
}

// ListSpecs lists the tenant's specs matching f, each with its leaf progress
// and whether it is blocked.
func (e *Engine) ListSpecs(ctx context.Context, p sdd.Principal, f sdd.SpecFilter) (out []sdd.Spec, err error) {
	err = e.read(ctx, p, sdd.RoleRead, func(tx *store.Tx) error {
		if out, err = tx.ListSpecs(ctx, p.TenantID, f); err != nil || len(out) == 0 {
			return err
		}
		return withProgress(ctx, tx, p.TenantID, out)
	})
	return out, err
}

// withProgress sets Progress and Blocked on each spec from the tenant's tasks and edges,
// loaded once instead of one tree per spec.
func withProgress(ctx context.Context, tx *store.Tx, tenant sdd.TenantID, specs []sdd.Spec) error {
	tasks, err := tx.ListTasks(ctx, tenant, store.TaskQuery{})
	if err != nil {
		return err
	}
	partOf, err := tx.EdgesOf(ctx, tenant, sdd.RelPartOf)
	if err != nil {
		return err
	}
	dependsOn, err := tx.EdgesOf(ctx, tenant, sdd.RelDependsOn)
	if err != nil {
		return err
	}
	targets := make([]sdd.Ref, len(dependsOn))
	for i, e := range dependsOn {
		targets[i] = e.To
	}
	status, err := tx.Statuses(ctx, tenant, targets)
	if err != nil {
		return err
	}
	blocked := sdd.BlockedBy(dependsOn, status)
	tasksOf, edgesOf, specOf := map[string][]sdd.Task{}, map[string][]sdd.Edge{}, map[int64]string{}
	for _, t := range tasks {
		tasksOf[t.Spec] = append(tasksOf[t.Spec], t)
		specOf[int64(t.ID)] = t.Spec
	}
	for _, e := range partOf {
		if e.From.Type == sdd.NodeTask {
			edgesOf[specOf[e.From.ID]] = append(edgesOf[specOf[e.From.ID]], e)
		}
	}
	for i, s := range specs {
		pr, _ := sdd.Rollup(tasksOf[s.Name], edgesOf[s.Name], blocked)
		specs[i].Progress = &pr
		specs[i].Blocked = len(blocked[s.Ref()]) > 0
	}
	return nil
}

// GetSpec returns the spec with its latest documents, approval, leaf progress
// and the unsatisfied depends_on targets of the spec.
func (e *Engine) GetSpec(ctx context.Context, p sdd.Principal, ref string) (v sdd.SpecView, err error) {
	err = e.read(ctx, p, sdd.RoleRead, func(tx *store.Tx) error {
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
		v.Progress, _ = sdd.Rollup(tr.tasks, tr.edges, tr.blocked)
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
func (e *Engine) UpdateSpec(ctx context.Context, p sdd.Principal, ref string, patch sdd.SpecPatch) (s sdd.Spec, err error) {
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		if s, err = spec(ctx, tx, p.TenantID, ref); err != nil {
			return err
		}
		if patch.Title != nil || patch.Labels != nil {
			in := sdd.SpecInput{Name: s.Name, Title: s.Title, Labels: s.Labels}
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
			if err := event(ctx, tx, p, s, sdd.EvSpecUpdated, nil); err != nil {
				return err
			}
		}
		if patch.Status != nil {
			if err := sdd.SpecTransition(s.Status, *patch.Status); err != nil {
				return err
			}
			if *patch.Status == sdd.SpecReview {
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
func publishChanged(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec) error {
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
// lost guarded update is sdd.ErrConflict.
func setStatus(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec, to sdd.SpecStatus) error {
	ok, err := tx.SetSpecStatus(ctx, p.TenantID, s.ID, s.Status, to)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: spec %s is no longer %s", sdd.ErrConflict, s.Name, s.Status)
	}
	return event(ctx, tx, p, s, sdd.EvSpecStatus, map[string]string{"from": string(s.Status), "to": string(to)})
}

// Approve decides on a spec in review: approve moves it to approved, reject
// back to draft. The approval snapshots the latest document versions.
func (e *Engine) Approve(ctx context.Context, p sdd.Principal, ref string, in sdd.ApprovalInput) (a sdd.Approval, err error) {
	if err = e.allow(p, sdd.RoleApprove); err != nil {
		return a, err
	}
	var to sdd.SpecStatus
	switch in.Verdict {
	case sdd.VerdictApprove:
		to = sdd.SpecApproved
	case sdd.VerdictReject:
		to = sdd.SpecDraft
	}
	if to == "" || utf8.RuneCountInString(in.Note) > 500 {
		return a, fmt.Errorf("%w: verdict must be approve or reject and the note at most 500 characters", sdd.ErrInvalid)
	}
	err = e.write(ctx, p, sdd.RoleApprove, func(tx *store.Tx) error {
		s, err := spec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		if s.Status != sdd.SpecReview {
			return fmt.Errorf("%w: spec %s is %s, not review", sdd.ErrConflict, s.Name, s.Status)
		}
		if err := setStatus(ctx, tx, p, s, to); err != nil {
			return err
		}
		docs, err := tx.LatestDocs(ctx, p.TenantID, s.ID)
		if err != nil {
			return err
		}
		versions := map[sdd.DocKind]int{}
		for _, d := range docs {
			versions[d.Kind] = max(versions[d.Kind], d.Version)
		}
		a, err = tx.InsertApproval(ctx, p.TenantID, s.ID, sdd.Approval{Verdict: in.Verdict, Note: in.Note, By: p.Subject, Versions: versions})
		if err != nil {
			return err
		}
		vs, err := json.Marshal(versions)
		if err != nil {
			return err
		}
		return event(ctx, tx, p, s, sdd.EvApproval, map[string]string{"verdict": string(in.Verdict), "versions": string(vs)})
	})
	return a, err
}

// ListApprovals lists the spec's decisions, newest first.
func (e *Engine) ListApprovals(ctx context.Context, p sdd.Principal, ref string) (out []sdd.Approval, err error) {
	err = e.read(ctx, p, sdd.RoleRead, func(tx *store.Tx) error {
		s, err := spec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		out, err = tx.ListApprovals(ctx, p.TenantID, s.ID)
		return err
	})
	return out, err
}
