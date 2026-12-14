package store

import (
	"context"
	"slices"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const cardSelect = `SELECT c.id, s.name, c.kind, c.topic, c.parent_id, c.position, c.title, c.body, c.created_by, c.created_at, c.updated_at
	FROM cards c JOIN specs s ON s.tenant_id = c.tenant_id AND s.id = c.spec_id WHERE c.tenant_id = ?`

func scanCard(r scanner) (skills.Card, error) {
	var c skills.Card
	err := r.Scan(&c.ID, &c.Spec, &c.Kind, &c.Topic, &c.Parent, &c.Position, &c.Title, &c.Body, &c.CreatedBy, ts{&c.CreatedAt}, ts{&c.UpdatedAt})
	return c, err
}

// InsertCard stores a card at in.Parent and in.Position exactly as given; the
// engine owns the tree rules and makes room with ShiftCards first. A missing
// spec is skills.ErrNotFound.
func (tx *Tx) InsertCard(ctx context.Context, t skills.TenantID, spec skills.SpecID, in skills.CardInput, by string) (skills.Card, error) {
	var id int
	err := tx.row(ctx, `INSERT INTO cards (tenant_id, spec_id, kind, topic, parent_id, position, title, body, created_by)
		SELECT s.tenant_id, s.id, ?, ?, ?, ?, ?, ?, ? FROM specs s WHERE s.tenant_id = ? AND s.id = ? RETURNING id`,
		in.Kind, in.Topic, in.Parent, in.Position, in.Title, in.Body, by, t, spec).Scan(&id)
	if err != nil {
		return skills.Card{}, notFound(err, skills.ErrNotFound)
	}
	return tx.GetCard(ctx, t, id)
}

// GetCard returns the card with id, else skills.ErrNotFound.
func (tx *Tx) GetCard(ctx context.Context, t skills.TenantID, id int) (skills.Card, error) {
	c, err := scanCard(tx.row(ctx, cardSelect+` AND c.id = ?`, t, id))
	return c, notFound(err, skills.NotFound("card %d", id))
}

// ListCards returns every card of one tree, ordered by parent then position;
// the root comes first.
func (tx *Tx) ListCards(ctx context.Context, t skills.TenantID, spec skills.SpecID, k skills.CardKey) ([]skills.Card, error) {
	return collect(ctx, tx, scanCard, cardSelect+` AND c.spec_id = ? AND c.kind = ? AND c.topic = ?
		ORDER BY c.parent_id, c.position, c.id`, t, spec, k.Kind, k.Topic)
}

// CardKeys returns the key of every non-empty tree of a spec, ordered by kind then topic.
func (tx *Tx) CardKeys(ctx context.Context, t skills.TenantID, spec skills.SpecID) ([]skills.CardKey, error) {
	return collect(ctx, tx, func(r scanner) (k skills.CardKey, err error) {
		return k, r.Scan(&k.Kind, &k.Topic)
	}, `SELECT DISTINCT kind, topic FROM cards WHERE tenant_id = ? AND spec_id = ? ORDER BY kind, topic`, t, spec)
}

// UpdateCardFields sets the non-nil fields; a missing card is skills.ErrNotFound.
func (tx *Tx) UpdateCardFields(ctx context.Context, t skills.TenantID, id int, p skills.CardPatch) error {
	q, args := `UPDATE cards SET updated_at = {now}`, []any{}
	if p.Title != nil {
		q, args = q+`, title = ?`, append(args, *p.Title)
	}
	if p.Body != nil {
		q, args = q+`, body = ?`, append(args, *p.Body)
	}
	n, err := tx.exec(ctx, q+` WHERE tenant_id = ? AND id = ?`, append(args, t, id)...)
	if err == nil && n == 0 {
		return skills.ErrNotFound
	}
	return err
}

// SetCardPlace moves a card under parent at position; siblings are untouched.
// A missing card is skills.ErrNotFound.
func (tx *Tx) SetCardPlace(ctx context.Context, t skills.TenantID, id, parent, position int) error {
	n, err := tx.exec(ctx, `UPDATE cards SET parent_id = ?, position = ?, updated_at = {now}
		WHERE tenant_id = ? AND id = ?`, parent, position, t, id)
	if err == nil && n == 0 {
		return skills.ErrNotFound
	}
	return err
}

// ShiftCards adds delta to the position of every child of parent in the tree
// whose position is at least from.
func (tx *Tx) ShiftCards(ctx context.Context, t skills.TenantID, spec skills.SpecID, k skills.CardKey, parent, from, delta int) error {
	_, err := tx.exec(ctx, `UPDATE cards SET position = position + ?
		WHERE tenant_id = ? AND spec_id = ? AND kind = ? AND topic = ? AND parent_id = ? AND position >= ?`,
		delta, t, spec, k.Kind, k.Topic, parent, from)
	return err
}

// DeleteCards removes the cards with the given ids and returns how many
// existed. Any number of ids is accepted; they are deleted in chunks of
// refsPerQuery.
func (tx *Tx) DeleteCards(ctx context.Context, t skills.TenantID, ids []int) (int64, error) {
	var total int64
	for chunk := range slices.Chunk(ids, refsPerQuery) {
		args := []any{t}
		for _, id := range chunk {
			args = append(args, id)
		}
		n, err := tx.exec(ctx, `DELETE FROM cards WHERE tenant_id = ? AND id IN (`+marks(len(chunk))+`)`, args...)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}
