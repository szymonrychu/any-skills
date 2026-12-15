package store

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/skills"
)

func itoa(n int) string { return strconv.Itoa(n) }

// NewEvent is an event to append. Skill is zero for an event about no skill.
type NewEvent struct {
	Skill                   skills.SkillID
	Action                  string
	Actor, ActorName, Agent string
	Data                    json.RawMessage // a JSON object; empty is {}
}

// InsertEvent appends the event to the tenant's history and returns its
// sequence number; the time is the database's.
func (tx *Tx) InsertEvent(ctx context.Context, t skills.TenantID, e NewEvent) (int64, error) {
	data := string(e.Data)
	if data == "" {
		data = "{}"
	}
	var seq int64
	err := tx.row(ctx, `INSERT INTO events (tenant_id, skill_id, action, actor, actor_name, agent, data) VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING seq`,
		t, nullInt(int64(e.Skill)), e.Action, e.Actor, e.ActorName, e.Agent, data).Scan(&seq)
	return seq, err
}

// eventOrder is the order of a list of events: oldest first when polling
// forward (after without before), so a limit cuts the newest and never the
// middle; otherwise newest first.
func eventOrder(after, before int64) string {
	if after > 0 && before == 0 {
		return "ASC"
	}
	return "DESC"
}

// ListEvents returns the tenant's events newest first (oldest first with after and no before), those with seq above
// after and, when before is above 0, below before, about one skill (0: any) and
// at most limit (0: all). The skill is named as it is now, deleted ones too.
func (tx *Tx) ListEvents(ctx context.Context, t skills.TenantID, skill skills.SkillID, after, before int64, limit int) ([]skills.Event, error) {
	q := `SELECT e.seq, COALESCE(s.name, ''), e.action, e.actor, e.actor_name, e.agent, e.created_at, e.data FROM events e
		LEFT JOIN skills s ON s.tenant_id = e.tenant_id AND s.id = e.skill_id
		WHERE e.tenant_id = ? AND e.seq > ? AND (? = 0 OR e.seq < ?) AND (? = 0 OR e.skill_id = ?) ORDER BY e.seq ` + eventOrder(after, before)
	args := []any{t, after, before, before, skill, skill}
	if limit > 0 {
		q, args = q+` LIMIT ?`, append(args, limit)
	}
	return collect(ctx, tx, scanEvent, q, args...)
}

// ListPublishedEvents returns the tenant's events newest first, with seq above
// after and, when before is above 0, below before, at most limit (0: all): those about no skill and those about a live skill
// that has a published version, matched by skill id (a deleted skill that
// shared a name is not).
func (tx *Tx) ListPublishedEvents(ctx context.Context, t skills.TenantID, after, before int64, limit int) ([]skills.Event, error) {
	q := `SELECT e.seq, COALESCE(s.name, ''), e.action, e.actor, e.actor_name, e.agent, e.created_at, e.data FROM events e
		LEFT JOIN skills s ON s.tenant_id = e.tenant_id AND s.id = e.skill_id
		WHERE e.tenant_id = ? AND e.seq > ? AND (? = 0 OR e.seq < ?) AND (e.skill_id IS NULL OR (s.deleted_at IS NULL AND s.published_version IS NOT NULL)) ORDER BY e.seq ` + eventOrder(after, before)
	args := []any{t, after, before, before}
	if limit > 0 {
		q, args = q+` LIMIT ?`, append(args, limit)
	}
	return collect(ctx, tx, scanEvent, q, args...)
}

func scanEvent(r scanner) (e skills.Event, err error) {
	var data string
	if err = r.Scan(&e.Seq, &e.Skill, &e.Action, &e.Actor, &e.ActorName, &e.Agent, ts{&e.At}, &data); err != nil {
		return e, err
	}
	e.Data = json.RawMessage(data)
	return e, nil
}
