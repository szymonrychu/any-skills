package engine

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// AdminTenantPurge deletes every row of tenant, the cards, files and versions of
// its deleted skills too, in one transaction. It is local administration, gated
// as AdminExport is: p must be an admin. A tenant that is still in the config is
// refused, so a purge cannot take the data of a tenant that is served. One
// tenant_purged line goes to the log; no event is written, as the events go with
// the rows.
func (e *Engine) AdminTenantPurge(ctx context.Context, p skills.Principal, tenant string) (BackupReport, error) {
	if !p.Admin {
		return BackupReport{}, fmt.Errorf("%w: purging a tenant needs an admin principal", skills.ErrForbidden)
	}
	if !skills.ValidName(tenant) {
		return BackupReport{}, invalidf("%q is not a tenant name: %s", tenant, categoryNameHelp)
	}
	if e.configured(tenant) {
		return BackupReport{}, skills.Refused(skills.ErrConflict, fmt.Sprintf("tenant %s is still configured: remove it from the config first", tenant))
	}
	var counts map[string]int64
	err := e.st.Tx(ctx, func(tx *store.Tx) (err error) {
		counts, err = tx.PurgeTenant(ctx, skills.TenantID(tenant))
		return err
	})
	if err != nil {
		return BackupReport{}, err
	}
	slog.Info("tenant_purged", "tenant", tenant, "rows", counts, "by", p.Subject)
	return BackupReport{Dialect: e.st.Dialect(), SchemaVersion: e.st.Version(), Rows: counts}, nil
}

// configured reports whether the config serves tenant: as a declared tenant, as
// the default one or as the local one.
func (e *Engine) configured(tenant string) bool {
	if tenant == e.cfg.Tenancy.DefaultTenant || skills.TenantID(tenant) == e.tenant {
		return true
	}
	for _, tc := range e.cfg.Tenancy.Tenants {
		if tc.Name == tenant {
			return true
		}
	}
	return false
}
