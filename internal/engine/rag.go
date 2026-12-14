package engine

import (
	"context"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// settleWindow holds back fresh events: events.at is the transaction start on
// Postgres, so it must exceed the longest engine transaction.
const settleWindow = 10 * time.Second

// RAGCursor returns the last event seq pushed to any-rag for tenant t. It is a
// trusted worker API: no principal or role check, and never exposed through
// skills.Service.
func (e *Engine) RAGCursor(ctx context.Context, t skills.TenantID) (seq int64, err error) {
	err = e.st.Read(ctx, func(tx *store.Tx) error {
		seq, err = tx.RAGCursor(ctx, t)
		return err
	})
	return seq, err
}

// SetRAGCursor stores the last event seq pushed to any-rag for tenant t. It is
// a trusted worker API: no principal or role check, and never exposed through
// skills.Service.
func (e *Engine) SetRAGCursor(ctx context.Context, t skills.TenantID, seq int64) error {
	return e.st.Tx(ctx, func(tx *store.Tx) error { return tx.SetRAGCursor(ctx, t, seq) })
}

// PendingEvents returns at most limit events after seq, in seq order, up to
// the first one inside the settle window, so a Postgres transaction holding a
// lower seq that commits late is not skipped and a fresh lower seq is never
// passed by an older-looking higher one. It is a trusted worker API: no
// principal or role check, and never exposed through skills.Service.
func (e *Engine) PendingEvents(ctx context.Context, t skills.TenantID, after int64, limit int) (out []skills.Event, err error) {
	err = e.st.Read(ctx, func(tx *store.Tx) error {
		out, err = tx.Events(ctx, t, store.EventQuery{After: after, Limit: limit})
		return err
	})
	cutoff := e.now().Add(-settleWindow)
	for i, ev := range out {
		if !ev.At.Before(cutoff) {
			return out[:i], err
		}
	}
	return out, err
}
