package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// Card is a card row. Parent is zero for a root. Heading, Lead and Tail are the
// exact bytes of the heading line and of the text before and after the card
// (nil when not stored). Depth and SkillName are filled when reading.
type Card struct {
	ID        skills.CardID
	Skill     skills.SkillID
	SkillName string
	Parent    skills.CardID
	Position  int
	Depth     int
	Title     string
	Body      string
	Heading   *string
	Lead      *string
	Tail      *string
	NoHeading bool
	Rev       int
	UpdatedAt time.Time
}

// CardWrite is a card to write. Under, when above zero, makes the parent the
// card added at index Under-1 of the same call (its id is not known yet) and
// replaces Parent.
type CardWrite struct {
	Card
	Under int
}

const cardSelect = `SELECT c.id, c.skill_id, s.name, c.parent_id, c.position, c.title, c.body, c.heading, c.lead, c.tail, c.no_heading, c.rev, c.updated_at
	FROM cards c JOIN skills s ON s.tenant_id = c.tenant_id AND s.id = c.skill_id AND s.deleted_at IS NULL WHERE c.tenant_id = ?`

func scanCard(r scanner) (Card, error) {
	var c Card
	var parent sql.NullInt64
	var heading, lead, tail sql.NullString
	err := r.Scan(&c.ID, &c.Skill, &c.SkillName, &parent, &c.Position, &c.Title, &c.Body, &heading, &lead, &tail, &c.NoHeading, &c.Rev, ts{&c.UpdatedAt})
	c.Parent = skills.CardID(parent.Int64)
	for _, f := range []struct {
		dst **string
		src sql.NullString
	}{{&c.Heading, heading}, {&c.Lead, lead}, {&c.Tail, tail}} {
		if f.src.Valid {
			v := f.src.String
			*f.dst = &v
		}
	}
	return c, err
}

// GetCard returns the card of a live skill, else skills.ErrNotFound.
func (tx *Tx) GetCard(ctx context.Context, t skills.TenantID, id skills.CardID) (Card, error) {
	c, err := scanCard(tx.row(ctx, cardSelect+` AND c.id = ?`, t, id))
	return c, notFound(err, skills.NotFound("card"))
}

// ListCards returns the cards of a live skill in tree order: a card, then its
// children by position (and id), depth first. Roots have depth 0.
func (tx *Tx) ListCards(ctx context.Context, t skills.TenantID, skill skills.SkillID) ([]Card, error) {
	return tx.cards(ctx, t, skill)
}

// cards is ListCards; cards that cannot be reached from a root (a cycle, or a
// parent that is not a card of this skill) are an error, not silently dropped.
func (tx *Tx) cards(ctx context.Context, t skills.TenantID, skill skills.SkillID) ([]Card, error) {
	all, err := collect(ctx, tx, scanCard, cardSelect+` AND c.skill_id = ? ORDER BY c.position, c.id`, t, skill)
	if err != nil {
		return nil, err
	}
	kids := map[skills.CardID][]Card{}
	for _, c := range all {
		kids[c.Parent] = append(kids[c.Parent], c)
	}
	out := make([]Card, 0, len(all))
	var walk func(parent skills.CardID, depth int)
	walk = func(parent skills.CardID, depth int) {
		for _, c := range kids[parent] {
			c.Depth = depth
			out = append(out, c)
			walk(c.ID, depth+1)
		}
	}
	walk(0, 0)
	if len(out) != len(all) {
		return nil, errors.New("store: cards do not form a tree")
	}
	return out, nil
}

func (tx *Tx) insertCard(ctx context.Context, t skills.TenantID, skill skills.SkillID, c Card) (skills.CardID, error) {
	rev := c.Rev
	if rev == 0 {
		rev = 1
	}
	var id skills.CardID
	// The select makes a skill of another tenant, or a deleted one, insert nothing.
	err := tx.row(ctx, `INSERT INTO cards (tenant_id, skill_id, parent_id, position, title, body, heading, lead, tail, no_heading, rev)
		SELECT s.tenant_id, s.id, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM skills s WHERE s.tenant_id = ? AND s.id = ? AND s.deleted_at IS NULL RETURNING id`,
		nullInt(int64(c.Parent)), c.Position, c.Title, c.Body, nullStr(c.Heading), nullStr(c.Lead), nullStr(c.Tail), tx.flag(c.NoHeading), rev, t, skill).Scan(&id)
	return id, notFound(err, skills.NotFound("skill"))
}

// insertCards adds the cards in order and returns their ids.
func (tx *Tx) insertCards(ctx context.Context, t skills.TenantID, skill skills.SkillID, added []CardWrite) ([]skills.CardID, error) {
	ids := make([]skills.CardID, 0, len(added))
	for i, w := range added {
		if w.Under > 0 {
			if w.Under > i {
				return nil, skills.ErrInvalid
			}
			w.Parent = ids[w.Under-1]
		}
		id, err := tx.insertCard(ctx, t, skill, w.Card)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// ReplaceCards removes every card of the live skill (and with them their draft
// mentions) and adds the given ones, parents before children; it returns the new
// ids in order.
func (tx *Tx) ReplaceCards(ctx context.Context, t skills.TenantID, skill skills.SkillID, tree []CardWrite) ([]skills.CardID, error) {
	if _, err := tx.SkillByID(ctx, t, skill); err != nil {
		return nil, err
	}
	if err := tx.deferForeignKeys(ctx); err != nil {
		return nil, err
	}
	if _, err := tx.exec(ctx, `DELETE FROM cards WHERE tenant_id = ? AND skill_id = ?`, t, skill); err != nil {
		return nil, err
	}
	ids, err := tx.insertCards(ctx, t, skill, tree)
	if err != nil {
		return nil, err
	}
	return ids, tx.checkTree(ctx, t, skill)
}

// SaveCards writes one edit of a live skill's tree: the cards in removed go
// (with their draft mentions), the cards in changed are stored as given (every
// column but the skill), the cards in added are inserted in order. It returns
// the ids of added. The tree must be whole again at the end; a card left below
// a removed one is an error.
func (tx *Tx) SaveCards(ctx context.Context, t skills.TenantID, skill skills.SkillID, changed []CardWrite, removed []skills.CardID, added []CardWrite) ([]skills.CardID, error) {
	if _, err := tx.SkillByID(ctx, t, skill); err != nil {
		return nil, err
	}
	if err := tx.deferForeignKeys(ctx); err != nil {
		return nil, err
	}
	for chunk := range slices.Chunk(removed, refsPerQuery) {
		args := []any{t, skill}
		for _, id := range chunk {
			args = append(args, id)
		}
		if _, err := tx.exec(ctx, `DELETE FROM cards WHERE tenant_id = ? AND skill_id = ? AND id IN (`+marks(len(chunk))+`)`, args...); err != nil {
			return nil, err
		}
	}
	ids, err := tx.insertCards(ctx, t, skill, added)
	if err != nil {
		return nil, err
	}
	for _, w := range changed {
		if w.Under > 0 {
			if w.Under > len(ids) {
				return nil, skills.ErrInvalid
			}
			w.Parent = ids[w.Under-1]
		}
		n, err := tx.exec(ctx, `UPDATE cards SET parent_id = ?, position = ?, title = ?, body = ?, heading = ?, lead = ?, tail = ?, no_heading = ?,
			rev = ?, updated_at = {now} WHERE tenant_id = ? AND skill_id = ? AND id = ?`,
			nullInt(int64(w.Parent)), w.Position, w.Title, w.Body, nullStr(w.Heading), nullStr(w.Lead), nullStr(w.Tail), tx.flag(w.NoHeading), w.Rev, t, skill, w.ID)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, skills.NotFound("card")
		}
	}
	return ids, tx.checkTree(ctx, t, skill)
}

// checkTree fails when the cards of the skill are not a forest: a parent that
// is gone or of another skill, or a cycle. SQLite does not report the pending
// violations of a deferred foreign key when they are switched back on, and
// neither database knows cycles.
func (tx *Tx) checkTree(ctx context.Context, t skills.TenantID, skill skills.SkillID) error {
	if err := tx.foreignKeysNow(ctx); err != nil {
		return err
	}
	_, err := tx.cards(ctx, t, skill)
	return err
}
