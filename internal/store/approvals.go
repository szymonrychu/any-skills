package store

import (
	"context"
	"encoding/json"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const approvalSelect = `SELECT a.id, s.name, a.verdict, a.note, a.by_subject, a.at, a.versions FROM approvals a
	JOIN specs s ON s.tenant_id = a.tenant_id AND s.id = a.spec_id WHERE a.tenant_id = ? AND a.spec_id = ?`

func scanApproval(r scanner) (skills.Approval, error) {
	var a skills.Approval
	var versions string
	if err := r.Scan(&a.ID, &a.Spec, &a.Verdict, &a.Note, &a.By, ts{&a.At}, &versions); err != nil {
		return a, err
	}
	return a, json.Unmarshal([]byte(versions), &a.Versions)
}

// InsertApproval records a decision (Verdict, Note, By, Versions of a) and
// returns it with its id, time and spec name; a missing spec is skills.ErrNotFound.
func (tx *Tx) InsertApproval(ctx context.Context, t skills.TenantID, id skills.SpecID, a skills.Approval) (skills.Approval, error) {
	versions, err := json.Marshal(a.Versions)
	if err != nil {
		return skills.Approval{}, err
	}
	var aid int64
	err = tx.row(ctx, `INSERT INTO approvals (tenant_id, spec_id, verdict, note, by_subject, versions)
		SELECT s.tenant_id, s.id, ?, ?, ?, ? FROM specs s WHERE s.tenant_id = ? AND s.id = ? RETURNING id`,
		a.Verdict, a.Note, a.By, string(versions), t, id).Scan(&aid)
	if err != nil {
		return skills.Approval{}, notFound(err, skills.ErrNotFound)
	}
	return scanApproval(tx.row(ctx, approvalSelect+` AND a.id = ?`, t, id, aid))
}

// ListApprovals returns the spec's decisions, newest first.
func (tx *Tx) ListApprovals(ctx context.Context, t skills.TenantID, id skills.SpecID) ([]skills.Approval, error) {
	return collect(ctx, tx, scanApproval, approvalSelect+` ORDER BY a.id DESC`, t, id)
}
