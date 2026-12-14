package store

import (
	"context"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// taskRef is the task of a comment or decision; 0 is the spec itself.
func taskRef(id int64) *skills.Ref {
	if id == 0 {
		return nil
	}
	return &skills.Ref{Type: skills.NodeTask, ID: id}
}

const commentSelect = `SELECT c.id, s.name, c.task_id, c.body, c.created_by, c.created_at
	FROM comments c JOIN specs s ON s.tenant_id = c.tenant_id AND s.id = c.spec_id WHERE c.tenant_id = ?`

func scanComment(r scanner) (skills.Comment, error) {
	var c skills.Comment
	var task int64
	err := r.Scan(&c.ID, &c.Spec, &task, &c.Body, &c.CreatedBy, ts{&c.CreatedAt})
	c.Task = taskRef(task)
	return c, err
}

// InsertComment appends a comment on spec (task 0) or one of its tasks.
func (tx *Tx) InsertComment(ctx context.Context, t skills.TenantID, spec skills.SpecID, task skills.TaskID, body, by string) (skills.Comment, error) {
	var id int64
	err := tx.row(ctx, `INSERT INTO comments (tenant_id, spec_id, task_id, body, created_by) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		t, spec, task, body, by).Scan(&id)
	if err != nil {
		return skills.Comment{}, err
	}
	return scanComment(tx.row(ctx, commentSelect+` AND c.id = ?`, t, id))
}

// ListComments returns the comments on spec (task 0) or one of its tasks, oldest first.
func (tx *Tx) ListComments(ctx context.Context, t skills.TenantID, spec skills.SpecID, task skills.TaskID) ([]skills.Comment, error) {
	return collect(ctx, tx, scanComment, commentSelect+` AND c.spec_id = ? AND c.task_id = ? ORDER BY c.id`, t, spec, task)
}

const decisionSelect = `SELECT d.id, s.name, d.task_id, d.question, d.options, d.recommended, d.chosen, d.note,
	d.replaced_by, d.withdrawn, d.decided_by, d.decided_at, d.created_by, d.created_at
	FROM decisions d JOIN specs s ON s.tenant_id = d.tenant_id AND s.id = d.spec_id WHERE d.tenant_id = ?`

// nullTS scans a nullable timestamp into a nil or set pointer.
type nullTS struct{ t **time.Time }

func (n nullTS) Scan(v any) error {
	if v == nil {
		*n.t = nil
		return nil
	}
	var at time.Time
	if err := (ts{&at}).Scan(v); err != nil {
		return err
	}
	*n.t = &at
	return nil
}

func scanDecision(r scanner) (skills.Decision, error) {
	var d skills.Decision
	var task, withdrawn int64
	err := r.Scan(&d.ID, &d.Spec, &task, &d.Question, strList{&d.Options}, &d.Recommended, &d.Chosen, &d.Note,
		&d.ReplacedBy, &withdrawn, &d.DecidedBy, nullTS{&d.DecidedAt}, &d.CreatedBy, ts{&d.CreatedAt})
	d.Task = taskRef(task)
	d.Withdrawn = withdrawn != 0
	return d, err
}

// InsertDecision stores a decision on spec (task 0) or one of its tasks; a
// chosen option is stamped decided by by now.
func (tx *Tx) InsertDecision(ctx context.Context, t skills.TenantID, spec skills.SpecID, task skills.TaskID, in skills.DecisionInput, by string) (skills.Decision, error) {
	decidedBy, decidedAt := "", "NULL"
	if in.Chosen >= 0 {
		decidedBy, decidedAt = by, "{now}"
	}
	var id int64
	err := tx.row(ctx, `INSERT INTO decisions (tenant_id, spec_id, task_id, question, options, recommended, chosen, note, decided_by, decided_at, created_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, `+decidedAt+`, ?) RETURNING id`,
		t, spec, task, in.Question, strList{&in.Options}, in.Recommended, in.Chosen, in.Note, decidedBy, by).Scan(&id)
	if err != nil {
		return skills.Decision{}, err
	}
	return tx.GetDecision(ctx, t, id)
}

// GetDecision returns the decision with id, else skills.ErrNotFound.
func (tx *Tx) GetDecision(ctx context.Context, t skills.TenantID, id int64) (skills.Decision, error) {
	d, err := scanDecision(tx.row(ctx, decisionSelect+` AND d.id = ?`, t, id))
	return d, notFound(err, skills.NotFound("decision %d", id))
}

// SetDecision records chosen (and note) as decided by by now.
func (tx *Tx) SetDecision(ctx context.Context, t skills.TenantID, id int64, chosen int, note, by string) error {
	n, err := tx.exec(ctx, `UPDATE decisions SET chosen = ?, note = ?, decided_by = ?, decided_at = {now}
		WHERE tenant_id = ? AND id = ?`, chosen, note, by, t, id)
	if err == nil && n == 0 {
		return skills.NotFound("decision %d", id)
	}
	return err
}

// RetireDecision marks decision id as replaced by replacedBy (when not 0) or
// withdrawn, and replaces its note when note is not empty.
func (tx *Tx) RetireDecision(ctx context.Context, t skills.TenantID, id, replacedBy int64, note string) error {
	withdrawn := 0
	if replacedBy == 0 {
		withdrawn = 1
	}
	n, err := tx.exec(ctx, `UPDATE decisions SET replaced_by = ?, withdrawn = ?, note = CASE WHEN ? = '' THEN note ELSE ? END
		WHERE tenant_id = ? AND id = ?`, replacedBy, withdrawn, note, note, t, id)
	if err == nil && n == 0 {
		return skills.NotFound("decision %d", id)
	}
	return err
}

// ListDecisions returns the decisions of spec and its tasks, oldest first.
func (tx *Tx) ListDecisions(ctx context.Context, t skills.TenantID, spec skills.SpecID) ([]skills.Decision, error) {
	return collect(ctx, tx, scanDecision, decisionSelect+` AND d.spec_id = ? ORDER BY d.id`, t, spec)
}
