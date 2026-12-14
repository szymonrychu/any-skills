// Package engine is the local sdd.Service: access checks, spec resolution,
// guarded transitions and events over the store.
package engine

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/szymonrychu/any-sdd/internal/config"
	"github.com/szymonrychu/any-sdd/internal/sdd"
	"github.com/szymonrychu/any-sdd/internal/store"
)

// Engine implements sdd.Service on one store.
type Engine struct {
	cfg    *config.Config
	st     *store.Store
	tenant sdd.TenantID // the local tenant, "" when opened for every tenant
	now    func() time.Time
}

var _ sdd.Service = (*Engine)(nil)

// New opens the store of tenant (cfg.DatabaseFor); tenant "" opens the shared database.
func New(ctx context.Context, cfg *config.Config, tenant string) (*Engine, error) {
	st, err := store.Open(ctx, cfg.DatabaseFor(tenant))
	if err != nil {
		return nil, err
	}
	return &Engine{cfg: cfg, st: st, tenant: sdd.TenantID(tenant), now: time.Now}, nil
}

// Close closes the store.
func (e *Engine) Close() error { return e.st.Close() }

// Ping checks the store is reachable.
func (e *Engine) Ping(ctx context.Context) error { return e.st.Ping(ctx) }

// LocalPrincipal is the resolved identity of local commands: local.principal in
// the local tenant (else tenancy.default_tenant); group "*" grants every role.
func (e *Engine) LocalPrincipal() sdd.Principal {
	lp := e.cfg.Local.Principal
	t := e.tenant
	if t == "" {
		t = sdd.TenantID(e.cfg.Tenancy.DefaultTenant)
	}
	return e.Resolve(sdd.Principal{
		Subject: lp.Subject, TenantID: t, Groups: lp.Groups,
		AllGroups: slices.Contains(lp.Groups, sdd.WildcardGroup),
	})
}

// Resolve sets Admin when p holds the admin role of its tenant.
func (e *Engine) Resolve(p sdd.Principal) sdd.Principal {
	p.Admin = e.access(p.TenantID).Allows(p, sdd.RoleAdmin)
	return p
}

// Tenants lists the tenants served: the local one, else the declared ones,
// else the default tenant.
func (e *Engine) Tenants() []sdd.TenantID {
	if e.tenant != "" {
		return []sdd.TenantID{e.tenant}
	}
	var out []sdd.TenantID
	for _, tc := range e.cfg.Tenancy.Tenants {
		out = append(out, sdd.TenantID(tc.Name))
	}
	if out == nil {
		out = []sdd.TenantID{sdd.TenantID(e.cfg.Tenancy.DefaultTenant)}
	}
	return out
}

// access is the tenant's own access block when non-empty, else the top-level one.
func (e *Engine) access(t sdd.TenantID) sdd.Access {
	a := e.cfg.Access
	for _, tc := range e.cfg.Tenancy.Tenants {
		if sdd.TenantID(tc.Name) == t && !tc.Access.IsZero() {
			a = tc.Access
		}
	}
	return accessOf(a)
}

func accessOf(a config.Access) sdd.Access {
	return sdd.Access{Readers: a.Readers, Writers: a.Writers, Approvers: a.Approvers, Admins: a.Admins}
}

func (e *Engine) allow(p sdd.Principal, r sdd.Role) error {
	if !e.access(p.TenantID).Allows(p, r) {
		return fmt.Errorf("%w: %s needs the %s role in tenant %q", sdd.ErrForbidden, p.Subject, r, p.TenantID)
	}
	return nil
}

// read checks role r and runs fn in a read transaction.
func (e *Engine) read(ctx context.Context, p sdd.Principal, r sdd.Role, fn func(*store.Tx) error) error {
	if err := e.allow(p, r); err != nil {
		return err
	}
	return e.st.Read(ctx, fn)
}

// write checks role r and runs fn in a write transaction.
func (e *Engine) write(ctx context.Context, p sdd.Principal, r sdd.Role, fn func(*store.Tx) error) error {
	if err := e.allow(p, r); err != nil {
		return err
	}
	return e.st.Tx(ctx, fn)
}

// spec resolves "S-<id>" or a name within the tenant.
func spec(ctx context.Context, tx *store.Tx, t sdd.TenantID, ref string) (sdd.Spec, error) {
	if r, err := sdd.ParseRef(ref); err == nil && r.Type == sdd.NodeSpec {
		return tx.SpecByID(ctx, t, sdd.SpecID(r.ID))
	}
	return tx.SpecByName(ctx, t, ref)
}

// writable refuses writes under an archived spec with sdd.ErrConflict.
func writable(s sdd.Spec) error {
	if s.Status == sdd.SpecArchived {
		return fmt.Errorf("%w: spec %s is archived", sdd.ErrConflict, s.Name)
	}
	return nil
}

// event appends an event on spec s with p as the actor.
func event(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec, kind sdd.EventKind, detail map[string]string) error {
	return record(ctx, tx, p, s.ID, s.Ref(), kind, detail)
}

// record appends an event on entity in spec id with p as the actor.
func record(ctx context.Context, tx *store.Tx, p sdd.Principal, id sdd.SpecID, entity sdd.Ref, kind sdd.EventKind, detail map[string]string) error {
	_, err := tx.AppendEvent(ctx, p.TenantID, id, sdd.Event{Entity: entity, Kind: kind, Actor: p.Subject, Detail: detail})
	return err
}

// Whoami returns the resolved caller; it needs no role so a caller can see why
// it is refused elsewhere.
func (e *Engine) Whoami(_ context.Context, p sdd.Principal) (sdd.Principal, error) {
	return e.Resolve(p), nil
}
