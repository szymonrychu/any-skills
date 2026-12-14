// Package engine is the local skills.Service: access checks, spec resolution,
// guarded transitions and events over the store.
package engine

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// Engine implements skills.Service on one store.
type Engine struct {
	cfg    *config.Config
	st     *store.Store
	tenant skills.TenantID // the local tenant, "" when opened for every tenant
	now    func() time.Time
}

var _ skills.Service = (*Engine)(nil)

// New opens the store of tenant (cfg.DatabaseFor); tenant "" opens the shared database.
func New(ctx context.Context, cfg *config.Config, tenant string) (*Engine, error) {
	st, err := store.Open(ctx, cfg.DatabaseFor(tenant))
	if err != nil {
		return nil, err
	}
	return &Engine{cfg: cfg, st: st, tenant: skills.TenantID(tenant), now: time.Now}, nil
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
	return skills.Access{Readers: a.Readers, Writers: a.Writers, Approvers: a.Approvers, Admins: a.Admins}
}

func (e *Engine) allow(p skills.Principal, r skills.Role) error {
	if !e.access(p.TenantID).Allows(p, r) {
		return fmt.Errorf("%w: %s needs the %s role in tenant %q", skills.ErrForbidden, p.Subject, r, p.TenantID)
	}
	return nil
}

// read checks role r and runs fn in a read transaction.
func (e *Engine) read(ctx context.Context, p skills.Principal, r skills.Role, fn func(*store.Tx) error) error {
	if err := e.allow(p, r); err != nil {
		return err
	}
	return e.st.Read(ctx, fn)
}

// write checks role r and runs fn in a write transaction.
func (e *Engine) write(ctx context.Context, p skills.Principal, r skills.Role, fn func(*store.Tx) error) error {
	if err := e.allow(p, r); err != nil {
		return err
	}
	return e.st.Tx(ctx, fn)
}

// spec resolves "S-<id>" or a name within the tenant.
func spec(ctx context.Context, tx *store.Tx, t skills.TenantID, ref string) (skills.Spec, error) {
	if r, err := skills.ParseRef(ref); err == nil && r.Type == skills.NodeSpec {
		return tx.SpecByID(ctx, t, skills.SpecID(r.ID))
	}
	return tx.SpecByName(ctx, t, ref)
}

// writable refuses writes under an archived spec with skills.ErrConflict.
func writable(s skills.Spec) error {
	if s.Status == skills.SpecArchived {
		return fmt.Errorf("%w: spec %s is archived", skills.ErrConflict, s.Name)
	}
	return nil
}

// event appends an event on spec s with p as the actor.
func event(ctx context.Context, tx *store.Tx, p skills.Principal, s skills.Spec, kind skills.EventKind, detail map[string]string) error {
	return record(ctx, tx, p, s.ID, s.Ref(), kind, detail)
}

// record appends an event on entity in spec id with p as the actor.
func record(ctx context.Context, tx *store.Tx, p skills.Principal, id skills.SpecID, entity skills.Ref, kind skills.EventKind, detail map[string]string) error {
	_, err := tx.AppendEvent(ctx, p.TenantID, id, skills.Event{Entity: entity, Kind: kind, Actor: p.Subject, Detail: detail})
	return err
}

// Whoami returns the resolved caller; it needs no role so a caller can see why
// it is refused elsewhere.
func (e *Engine) Whoami(_ context.Context, p skills.Principal) (skills.Principal, error) {
	return e.Resolve(p), nil
}
