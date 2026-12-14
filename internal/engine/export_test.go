package engine

import (
	"context"
	"time"

	"github.com/szymonrychu/any-sdd/internal/sdd"
	"github.com/szymonrychu/any-sdd/internal/store"
)

// SetStatusFrom moves task t (as observed earlier) to to in one transaction,
// so a stale observed status reaches the guarded store update.
func SetStatusFrom(ctx context.Context, e *Engine, p sdd.Principal, t sdd.Task, to sdd.TaskStatus) error {
	return e.st.Tx(ctx, func(tx *store.Tx) error {
		s, err := tx.SpecByName(ctx, p.TenantID, t.Spec)
		if err != nil {
			return err
		}
		return setTaskStatus(ctx, tx, p, s, t, to)
	})
}

// SetNow replaces the engine clock used by the settle window.
func SetNow(e *Engine, now func() time.Time) { e.now = now }
