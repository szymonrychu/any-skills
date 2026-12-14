package store

import (
	"context"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// Category is a category row; Skills counts its live skills.
type Category struct {
	ID     int64
	Name   string
	Rev    int
	Skills int
}

const categorySelect = `SELECT c.id, c.name, c.rev,
	(SELECT count(*) FROM skills s WHERE s.tenant_id = c.tenant_id AND s.category_id = c.id AND s.deleted_at IS NULL)
	FROM categories c WHERE c.tenant_id = ?`

func scanCategory(r scanner) (Category, error) {
	var c Category
	return c, r.Scan(&c.ID, &c.Name, &c.Rev, &c.Skills)
}

// InsertCategory adds a category; a taken name is skills.ErrExists.
func (tx *Tx) InsertCategory(ctx context.Context, t skills.TenantID, name string) (Category, error) {
	var c Category
	err := tx.row(ctx, `INSERT INTO categories (tenant_id, name) VALUES (?, ?) RETURNING id, name, rev, 0`, t, name).
		Scan(&c.ID, &c.Name, &c.Rev, &c.Skills)
	if isUnique(err) {
		return Category{}, skills.Exists("category %s", name)
	}
	return c, err
}

// CategoryByName returns the category, else skills.ErrNotFound.
func (tx *Tx) CategoryByName(ctx context.Context, t skills.TenantID, name string) (Category, error) {
	c, err := scanCategory(tx.row(ctx, categorySelect+` AND c.name = ?`, t, name))
	return c, notFound(err, skills.NotFound("category %s", name))
}

// CategoryByID returns the category, else skills.ErrNotFound.
func (tx *Tx) CategoryByID(ctx context.Context, t skills.TenantID, id int64) (Category, error) {
	c, err := scanCategory(tx.row(ctx, categorySelect+` AND c.id = ?`, t, id))
	return c, notFound(err, skills.NotFound("category"))
}

// ListCategories returns every category by name.
func (tx *Tx) ListCategories(ctx context.Context, t skills.TenantID) ([]Category, error) {
	return collect(ctx, tx, scanCategory, categorySelect+` ORDER BY c.name`, t)
}

// RenameCategory renames the category when its revision is still rev and
// reports whether it did; a taken name is skills.ErrExists.
func (tx *Tx) RenameCategory(ctx context.Context, t skills.TenantID, id int64, rev int, name string) (bool, error) {
	n, err := tx.exec(ctx, `UPDATE categories SET name = ?, rev = rev + 1 WHERE tenant_id = ? AND id = ? AND rev = ?`, name, t, id, rev)
	if isUnique(err) {
		return false, skills.Exists("category %s", name)
	}
	return n == 1, err
}

// DeleteCategory removes the category when its revision is still rev and no
// skill, live or deleted, uses it, and reports whether it did.
func (tx *Tx) DeleteCategory(ctx context.Context, t skills.TenantID, id int64, rev int) (bool, error) {
	n, err := tx.exec(ctx, `DELETE FROM categories WHERE tenant_id = ? AND id = ? AND rev = ?
		AND NOT EXISTS (SELECT 1 FROM skills s WHERE s.tenant_id = categories.tenant_id AND s.category_id = categories.id)`, t, id, rev)
	return n == 1, err
}
