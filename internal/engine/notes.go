package engine

import (
	"context"
	"fmt"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// target resolves a comment or decision target: T-<id> is a task (with its
// spec), anything else a spec name or S-<id> (task 0).
func target(ctx context.Context, tx *store.Tx, tenant skills.TenantID, ref string) (skills.Spec, skills.TaskID, skills.Ref, error) {
	if r, err := skills.ParseRef(ref); err == nil && r.Type == skills.NodeTask {
		t, err := tx.GetTask(ctx, tenant, skills.TaskID(r.ID))
		if err != nil {
			return skills.Spec{}, 0, r, err
		}
		s, err := tx.SpecByName(ctx, tenant, t.Spec)
		return s, t.ID, r, err
	}
	s, err := spec(ctx, tx, tenant, ref)
	return s, 0, s.Ref(), err
}

// AddComment appends a comment to a spec or task of a non-archived spec.
func (e *Engine) AddComment(ctx context.Context, p skills.Principal, ref, body string) (c skills.Comment, err error) {
	if err = e.allow(p, skills.RoleWrite); err != nil {
		return c, err
	}
	if err = skills.ValidComment(body); err != nil {
		return c, err
	}
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		s, task, entity, err := target(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		if err := writable(s); err != nil {
			return err
		}
		if c, err = tx.InsertComment(ctx, p.TenantID, s.ID, task, body, p.Subject); err != nil {
			return err
		}
		return record(ctx, tx, p, s.ID, entity, skills.EvComment, map[string]string{"comment": strconv.FormatInt(c.ID, 10)})
	})
	return c, err
}

// ListComments returns the comments on a spec or task, oldest first.
func (e *Engine) ListComments(ctx context.Context, p skills.Principal, ref string) (out []skills.Comment, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		s, task, _, err := target(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		out, err = tx.ListComments(ctx, p.TenantID, s.ID, task)
		return err
	})
	return out, err
}

// AddDecision records a decision, open or (for an import) already chosen.
func (e *Engine) AddDecision(ctx context.Context, p skills.Principal, ref string, in skills.DecisionInput) (d skills.Decision, err error) {
	if err = e.allow(p, skills.RoleWrite); err != nil {
		return d, err
	}
	if err = in.Validate(); err != nil {
		return d, err
	}
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		s, task, entity, err := target(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		if err := writable(s); err != nil {
			return err
		}
		if in.Replaces != 0 {
			// before reading the decision it replaces; see Decide
			if err := tx.LockSpec(ctx, p.TenantID, s.ID); err != nil {
				return err
			}
		}
		var card skills.Card
		if in.Card != 0 {
			if card, err = markableCard(ctx, tx, p.TenantID, s, in.Card); err != nil {
				return err
			}
		}
		var old skills.Decision
		if in.Replaces != 0 {
			if old, err = tx.GetDecision(ctx, p.TenantID, in.Replaces); err != nil {
				return err
			}
			if err = replaceable(old, s); err != nil {
				return err
			}
		}
		if d, err = tx.InsertDecision(ctx, p.TenantID, s.ID, task, in, p.Subject); err != nil {
			return err
		}
		if in.Card != 0 {
			if err := placeMarker(ctx, tx, p, s, card, d.ID); err != nil {
				return err
			}
		}
		if err := record(ctx, tx, p, s.ID, entity, skills.EvDecision, decisionDetail(d, "added")); err != nil {
			return err
		}
		if in.Replaces == 0 {
			return nil
		}
		if err := tx.RetireDecision(ctx, p.TenantID, old.ID, d.ID, ""); err != nil {
			return err
		}
		old.ReplacedBy = d.ID
		return record(ctx, tx, p, s.ID, decisionEntity(s, old), skills.EvDecision, decisionDetail(old, "replaced"))
	})
	return d, err
}

// Decide chooses an option of an existing decision (choosing again changes
// it), marks it replaced by a newer decision of its spec, or withdraws it. A
// replaced or withdrawn decision accepts no further action (skills.ErrConflict).
func (e *Engine) Decide(ctx context.Context, p skills.Principal, id int64, in skills.DecideInput) (d skills.Decision, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := in.Validate(); err != nil {
			return err
		}
		if d, err = tx.GetDecision(ctx, p.TenantID, id); err != nil {
			return err
		}
		s, err := tx.SpecByName(ctx, p.TenantID, d.Spec)
		if err != nil {
			return err
		}
		if err := writable(s); err != nil {
			return err
		}
		// Lock the spec as card writes do, then read the decision again: under
		// READ COMMITTED two calls would otherwise both see it open (and each
		// other's targets unretired), so two replacements, or A and B replacing
		// each other, could both succeed.
		if err := tx.LockSpec(ctx, p.TenantID, s.ID); err != nil {
			return err
		}
		if d, err = tx.GetDecision(ctx, p.TenantID, id); err != nil {
			return err
		}
		if d.Retired() {
			return fmt.Errorf("%w: decision %d is %s", skills.ErrConflict, id, retiredState(d))
		}
		op := "decided"
		switch {
		case in.Chosen != nil:
			check := skills.DecisionInput{Question: d.Question, Options: d.Options, Recommended: d.Recommended, Chosen: *in.Chosen, Note: in.Note}
			if err := check.Validate(); err != nil {
				return err
			}
			if err := tx.SetDecision(ctx, p.TenantID, id, *in.Chosen, in.Note, p.Subject); err != nil {
				return err
			}
		case in.ReplacedBy != 0:
			if in.ReplacedBy == id {
				return fmt.Errorf("%w: a decision cannot replace itself", skills.ErrInvalid)
			}
			target, err := tx.GetDecision(ctx, p.TenantID, in.ReplacedBy)
			if err != nil {
				return err
			}
			if err := replaceable(target, s); err != nil {
				return err
			}
			op = "replaced"
			if err := tx.RetireDecision(ctx, p.TenantID, id, in.ReplacedBy, in.Note); err != nil {
				return err
			}
		default:
			op = "withdrawn"
			if err := tx.RetireDecision(ctx, p.TenantID, id, 0, in.Note); err != nil {
				return err
			}
		}
		if d, err = tx.GetDecision(ctx, p.TenantID, id); err != nil {
			return err
		}
		return record(ctx, tx, p, s.ID, decisionEntity(s, d), skills.EvDecision, decisionDetail(d, op))
	})
	return d, err
}

func retiredState(d skills.Decision) string {
	if d.Withdrawn {
		return "withdrawn"
	}
	return "replaced by decision " + strconv.FormatInt(d.ReplacedBy, 10)
}

// replaceable checks that d may take part in a replacement within spec s: it
// belongs to s (skills.ErrInvalid) and is not itself replaced or withdrawn
// (skills.ErrConflict), which also rules out loops.
func replaceable(d skills.Decision, s skills.Spec) error {
	if d.Spec != s.Name {
		return fmt.Errorf("%w: decision %d belongs to spec %s, not %s", skills.ErrInvalid, d.ID, d.Spec, s.Name)
	}
	if d.Retired() {
		return fmt.Errorf("%w: decision %d is %s", skills.ErrConflict, d.ID, retiredState(d))
	}
	return nil
}

// decisionEntity is the spec or task a decision belongs to.
func decisionEntity(s skills.Spec, d skills.Decision) skills.Ref {
	if d.Task != nil {
		return *d.Task
	}
	return s.Ref()
}

func decisionDetail(d skills.Decision, op string) map[string]string {
	m := map[string]string{"decision": strconv.FormatInt(d.ID, 10), "op": op}
	if d.Chosen >= 0 {
		m["chosen"] = d.Options[d.Chosen]
	}
	if d.ReplacedBy != 0 {
		m["replaced_by"] = strconv.FormatInt(d.ReplacedBy, 10)
	}
	return m
}

// ListDecisions returns a spec's decisions (its tasks' too), filtered by Open.
func (e *Engine) ListDecisions(ctx context.Context, p skills.Principal, f skills.DecisionFilter) (out []skills.Decision, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		s, err := spec(ctx, tx, p.TenantID, f.Spec)
		if err != nil {
			return err
		}
		out, err = tx.ListDecisions(ctx, p.TenantID, s.ID)
		return err
	})
	if err != nil || f.Open == nil {
		return out, err
	}
	kept := out[:0]
	for _, d := range out {
		if d.Open() == *f.Open {
			kept = append(kept, d)
		}
	}
	return kept, nil
}

// markableCard locks the spec as every card write does and returns card id,
// which must belong to s (else skills.ErrNotFound).
func markableCard(ctx context.Context, tx *store.Tx, t skills.TenantID, s skills.Spec, id int) (skills.Card, error) {
	if err := tx.LockSpec(ctx, t, s.ID); err != nil {
		return skills.Card{}, err
	}
	c, err := tx.GetCard(ctx, t, id)
	if err == nil && c.Spec != s.Name {
		err = skills.NotFound("card %d in spec %s", id, s.Name)
	}
	return c, err
}

// placeMarker appends the marker of decision id to the body of card c.
func placeMarker(ctx context.Context, tx *store.Tx, p skills.Principal, s skills.Spec, c skills.Card, id int64) error {
	body := skills.DecisionMarker(id)
	if c.Body != "" {
		sep := "\n\n"
		if fence := skills.OpenFence(c.Body); fence != "" {
			sep = "\n" + fence + sep // a marker inside a code fence would stay code
		}
		body = c.Body + sep + body
	}
	patch := skills.CardPatch{Body: &body}
	if err := patch.Validate(); err != nil {
		return err
	}
	if err := tx.UpdateCardFields(ctx, p.TenantID, c.ID, patch); err != nil {
		return err
	}
	c.Body = body
	return cardEvent(ctx, tx, p, s, "update", c)
}
