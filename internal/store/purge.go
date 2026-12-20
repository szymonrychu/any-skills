package store

import (
	"context"
	"fmt"
	"slices"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// PurgeTenant deletes every row of the tenant from every table of BackupTables,
// children first, and reports the rows removed per table (a Global table is
// left alone and not reported). It is the only call
// that removes the cards, files and versions of a deleted skill. Foreign keys
// are deferred, so the self-reference of cards needs no order.
func (tx *Tx) PurgeTenant(ctx context.Context, t skills.TenantID) (map[string]int64, error) {
	if t == "" {
		return nil, fmt.Errorf("%w: purge needs a tenant", skills.ErrInvalid)
	}
	if err := tx.deferForeignKeys(ctx); err != nil {
		return nil, err
	}
	counts := map[string]int64{}
	for _, tb := range slices.Backward(BackupTables) {
		if tb.Global {
			continue
		}
		// The name comes from BackupTables, never from input.
		n, err := tx.exec(ctx, "DELETE FROM "+tb.Name+" WHERE tenant_id = ?", t)
		if err != nil {
			return nil, fmt.Errorf("purge %s: %w", tb.Name, err)
		}
		counts[tb.Name] = n
	}
	return counts, tx.foreignKeysNow(ctx)
}
