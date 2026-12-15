package store

import (
	"context"
	"slices"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// SetDraftMentions makes ids the skills the card mentions. Every id must be a
// live skill of the tenant, else skills.ErrNotFound and nothing changes. A card
// of a deleted skill is skills.ErrNotFound.
func (tx *Tx) SetDraftMentions(ctx context.Context, t skills.TenantID, card skills.CardID, ids []skills.SkillID) error {
	if _, err := tx.GetCard(ctx, t, card); err != nil {
		return err
	}
	if _, err := tx.exec(ctx, `DELETE FROM draft_mentions WHERE tenant_id = ? AND card_id = ?`, t, card); err != nil {
		return err
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	for _, id := range ids {
		n, err := tx.exec(ctx, `INSERT INTO draft_mentions (tenant_id, skill_id, card_id, target_id)
			SELECT c.tenant_id, c.skill_id, c.id, s.id FROM cards c, skills s
			WHERE c.tenant_id = ? AND c.id = ? AND s.tenant_id = c.tenant_id AND s.id = ? AND s.deleted_at IS NULL`, t, card, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return skills.NotFound("skill")
		}
	}
	return nil
}

// SetPublishedMentions makes ids the skills the published version of skill
// mentions. Every id must be a live skill of the tenant, else skills.ErrNotFound
// and nothing changes.
func (tx *Tx) SetPublishedMentions(ctx context.Context, t skills.TenantID, skill skills.SkillID, ids []skills.SkillID) error {
	if _, err := tx.SkillByID(ctx, t, skill); err != nil {
		return err
	}
	if _, err := tx.exec(ctx, `DELETE FROM published_mentions WHERE tenant_id = ? AND skill_id = ?`, t, skill); err != nil {
		return err
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	for _, id := range ids {
		n, err := tx.exec(ctx, `INSERT INTO published_mentions (tenant_id, skill_id, target_id)
			SELECT ?, ?, s.id FROM skills s WHERE s.tenant_id = ? AND s.id = ? AND s.deleted_at IS NULL`, t, skill, t, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return skills.NotFound("skill")
		}
	}
	return nil
}

// MentionsOf returns every place that mentions the skill: a draft card of a live
// skill, or the published version of one (Version above zero). A skill's mention
// of itself is included. Ordered by skill name, draft cards first.
func (tx *Tx) MentionsOf(ctx context.Context, t skills.TenantID, target skills.SkillID) ([]skills.Mention, error) {
	return collect(ctx, tx, func(r scanner) (m skills.Mention, err error) {
		return m, r.Scan(&m.Skill, &m.Card, &m.CardTitle, &m.Version)
	}, `SELECT s.name, c.id, c.title, 0 FROM draft_mentions m
			JOIN skills s ON s.tenant_id = m.tenant_id AND s.id = m.skill_id AND s.deleted_at IS NULL
			JOIN cards c ON c.tenant_id = m.tenant_id AND c.id = m.card_id
			WHERE m.tenant_id = ? AND m.target_id = ?
		UNION ALL
		SELECT s.name, 0, '', s.published_version FROM published_mentions m
			JOIN skills s ON s.tenant_id = m.tenant_id AND s.id = m.skill_id AND s.deleted_at IS NULL AND s.published_version IS NOT NULL
			WHERE m.tenant_id = ? AND m.target_id = ?
		ORDER BY 1, 4, 2`, t, target, t, target)
}

// GraphEdge is one mention between live skills, by name.
type GraphEdge struct{ From, To string }

// GraphRows returns the live skills and the mentions between them. With drafts
// every live skill and the draft mentions; without, the skills that have a
// published version and the published mentions.
func (tx *Tx) GraphRows(ctx context.Context, t skills.TenantID, drafts bool) ([]Skill, []GraphEdge, error) {
	list, err := tx.ListSkills(ctx, t, SkillFilter{PublishedOnly: !drafts})
	if err != nil {
		return nil, nil, err
	}
	q := `SELECT DISTINCT a.name, b.name FROM published_mentions m
		JOIN skills a ON a.tenant_id = m.tenant_id AND a.id = m.skill_id AND a.deleted_at IS NULL AND a.published_version IS NOT NULL
		JOIN skills b ON b.tenant_id = m.tenant_id AND b.id = m.target_id AND b.deleted_at IS NULL AND b.published_version IS NOT NULL
		WHERE m.tenant_id = ? ORDER BY 1, 2`
	if drafts {
		q = `SELECT DISTINCT a.name, b.name FROM draft_mentions m
		JOIN skills a ON a.tenant_id = m.tenant_id AND a.id = m.skill_id AND a.deleted_at IS NULL
		JOIN skills b ON b.tenant_id = m.tenant_id AND b.id = m.target_id AND b.deleted_at IS NULL
		WHERE m.tenant_id = ? ORDER BY 1, 2`
	}
	edges, err := collect(ctx, tx, func(r scanner) (e GraphEdge, err error) { return e, r.Scan(&e.From, &e.To) }, q, t)
	return list, edges, err
}
