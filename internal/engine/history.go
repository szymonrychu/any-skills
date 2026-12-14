package engine

import (
	"context"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// History limits: a filter without a positive limit gets historyDefault, and
// no call returns more than historyMax events.
const (
	historyDefault = 100
	historyMax     = 1000
)

// History returns the tenant's events matching f in ascending seq.
func (e *Engine) History(ctx context.Context, p skills.Principal, f skills.HistoryFilter) (out []skills.Event, err error) {
	limit := min(f.Limit, historyMax)
	if limit <= 0 {
		limit = historyDefault
	}
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		q := store.EventQuery{Task: f.Task, After: f.After, Limit: limit}
		if f.Spec != "" {
			s, err := spec(ctx, tx, p.TenantID, f.Spec)
			if err != nil {
				return err
			}
			q.SpecID = s.ID
		}
		out, err = tx.Events(ctx, p.TenantID, q)
		return err
	})
	return out, err
}
