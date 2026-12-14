// Package engine is the local skills.Service: access checks over the store.
package engine

import (
	"context"
	"slices"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// Engine implements skills.Service on one store.
type Engine struct {
	skills.Unimplemented // until Task 19 of the plan implements every method

	cfg    *config.Config
	st     *store.Store
	tenant skills.TenantID // the local tenant, "" when opened for every tenant
}

var _ skills.Service = (*Engine)(nil)

// New opens the store of tenant (cfg.DatabaseFor); tenant "" opens the shared database.
func New(ctx context.Context, cfg *config.Config, tenant string) (*Engine, error) {
	st, err := store.Open(ctx, cfg.DatabaseFor(tenant))
	if err != nil {
		return nil, err
	}
	return &Engine{cfg: cfg, st: st, tenant: skills.TenantID(tenant)}, nil
}

// Close closes the store.
func (e *Engine) Close() error { return e.st.Close() }

// Ping checks the store is reachable.
func (e *Engine) Ping(ctx context.Context) error { return e.st.Ping(ctx) }

// LocalPrincipal is the resolved identity of local commands: local.principal in
// the local tenant (else tenancy.default_tenant); group "*" grants every role.
func (e *Engine) LocalPrincipal() skills.Principal {
	lp := e.cfg.Local.Principal
	t := e.tenant
	if t == "" {
		t = skills.TenantID(e.cfg.Tenancy.DefaultTenant)
	}
	return e.Resolve(skills.Principal{
		Subject: lp.Subject, TenantID: t, Groups: lp.Groups,
		AllGroups: slices.Contains(lp.Groups, skills.WildcardGroup),
	})
}

// Resolve sets Admin when p holds the admin role of its tenant.
func (e *Engine) Resolve(p skills.Principal) skills.Principal {
	p.Admin = e.access(p.TenantID).Allows(p, skills.RoleAdmin)
	return p
}

// Tenants lists the tenants served: the local one, else the declared ones,
// else the default tenant.
func (e *Engine) Tenants() []skills.TenantID {
	if e.tenant != "" {
		return []skills.TenantID{e.tenant}
	}
	var out []skills.TenantID
	for _, tc := range e.cfg.Tenancy.Tenants {
		out = append(out, skills.TenantID(tc.Name))
	}
	if out == nil {
		out = []skills.TenantID{skills.TenantID(e.cfg.Tenancy.DefaultTenant)}
	}
	return out
}

// access is the tenant's own access block when non-empty, else the top-level one.
func (e *Engine) access(t skills.TenantID) skills.Access {
	a := e.cfg.Access
	for _, tc := range e.cfg.Tenancy.Tenants {
		if skills.TenantID(tc.Name) == t && !tc.Access.IsZero() {
			a = tc.Access
		}
	}
	return accessOf(a)
}

func accessOf(a config.Access) skills.Access {
	return skills.Access{Readers: a.Readers, Writers: a.Writers, Admins: a.Admins}
}

// Roles implements skills.Service; it needs no role so a caller can see why it
// is refused elsewhere.
func (e *Engine) Roles(_ context.Context, p skills.Principal) ([]skills.Role, error) {
	a := e.access(p.TenantID)
	var out []skills.Role
	for _, r := range skills.Roles {
		if a.Allows(p, r) {
			out = append(out, r)
		}
	}
	return out, nil
}
