package store

import (
	"context"
	"slices"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const specCols = `id, name, title, status, labels, external_ref, created_by, created_at, updated_at`

func scanSpec(r scanner) (skills.Spec, error) {
	var s skills.Spec
	err := r.Scan(&s.ID, &s.Name, &s.Title, &s.Status, strList{&s.Labels}, &s.ExternalRef, &s.CreatedBy, ts{&s.CreatedAt}, ts{&s.UpdatedAt})
	return s, err
}

// InsertSpec creates a draft spec; a name taken in the tenant is skills.ErrExists.
func (tx *Tx) InsertSpec(ctx context.Context, t skills.TenantID, in skills.SpecInput, by string) (skills.Spec, error) {
	s, err := scanSpec(tx.row(ctx, `INSERT INTO specs (tenant_id, name, title, labels, external_ref, created_by)
		VALUES (?, ?, ?, ?, ?, ?) RETURNING `+specCols, t, in.Name, in.Title, strList{&in.Labels}, in.ExternalRef, by))
	if isUnique(err) {
		return skills.Spec{}, skills.Exists("spec %s", in.Name)
	}
	return s, err
}

// SpecByName returns the spec named name, else skills.ErrNotFound.
func (tx *Tx) SpecByName(ctx context.Context, t skills.TenantID, name string) (skills.Spec, error) {
	s, err := scanSpec(tx.row(ctx, `SELECT `+specCols+` FROM specs WHERE tenant_id = ? AND name = ?`, t, name))
	return s, notFound(err, skills.NotFound("spec %s", name))
}

// SpecByExternalRef returns the spec holding ref, else skills.ErrNotFound.
func (tx *Tx) SpecByExternalRef(ctx context.Context, t skills.TenantID, ref string) (skills.Spec, error) {
	s, err := scanSpec(tx.row(ctx, `SELECT `+specCols+` FROM specs WHERE tenant_id = ? AND external_ref = ? AND external_ref <> ''`, t, ref))
	return s, notFound(err, skills.NotFound("spec with external_ref %s", ref))
}

// SpecByID returns the spec with id, else skills.ErrNotFound.
func (tx *Tx) SpecByID(ctx context.Context, t skills.TenantID, id skills.SpecID) (skills.Spec, error) {
	s, err := scanSpec(tx.row(ctx, `SELECT `+specCols+` FROM specs WHERE tenant_id = ? AND id = ?`, t, id))
	return s, notFound(err, skills.NotFound("spec S-%d", id))
}

// ListSpecs returns the tenant's specs matching f, ordered by name.
func (tx *Tx) ListSpecs(ctx context.Context, t skills.TenantID, f skills.SpecFilter) ([]skills.Spec, error) {
	specs, err := collect(ctx, tx, scanSpec, `SELECT `+specCols+` FROM specs
		WHERE tenant_id = ? AND (? = '' OR status = ?) AND (? = '' OR external_ref = ?) ORDER BY name`,
		t, f.Status, f.Status, f.ExternalRef, f.ExternalRef)
	if f.Label == "" || err != nil {
		return specs, err
	}
	return slices.DeleteFunc(specs, func(s skills.Spec) bool { return !slices.Contains(s.Labels, f.Label) }), nil
}

// UpdateSpecFields sets the non-nil fields; a missing spec is skills.ErrNotFound.
func (tx *Tx) UpdateSpecFields(ctx context.Context, t skills.TenantID, id skills.SpecID, title *string, labels *[]string) error {
	q, args := `UPDATE specs SET updated_at = {now}`, []any{}
	if title != nil {
		q, args = q+`, title = ?`, append(args, *title)
	}
	if labels != nil {
		q, args = q+`, labels = ?`, append(args, strList{labels})
	}
	n, err := tx.exec(ctx, q+` WHERE tenant_id = ? AND id = ?`, append(args, t, id)...)
	if err == nil && n == 0 {
		return skills.ErrNotFound
	}
	return err
}

// SetSpecStatus moves the spec from one status to another; false when the
// spec is missing or no longer in from (the guarded update lost).
func (tx *Tx) SetSpecStatus(ctx context.Context, t skills.TenantID, id skills.SpecID, from, to skills.SpecStatus) (bool, error) {
	n, err := tx.exec(ctx, `UPDATE specs SET status = ?, updated_at = {now}
		WHERE tenant_id = ? AND id = ? AND status = ?`, to, t, id, from)
	return n == 1, err
}

// LockSpec serializes writes under spec id until the transaction ends: on
// Postgres it locks the spec row; SQLite already has a single writer.
func (tx *Tx) LockSpec(ctx context.Context, t skills.TenantID, id skills.SpecID) error {
	if !tx.pg {
		return nil
	}
	_, err := tx.exec(ctx, `SELECT id FROM specs WHERE tenant_id = ? AND id = ? FOR UPDATE`, t, id)
	return err
}
