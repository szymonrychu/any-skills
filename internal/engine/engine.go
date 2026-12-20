// Package engine is the local skills.Service: access checks over the store.
package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/ghskills"
	"github.com/szymonrychu/any-skills/internal/oidcsession"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// Engine implements skills.Service on one store.
type Engine struct {
	cfg    *config.Config
	st     *store.Store
	tenant skills.TenantID // the local tenant, "" when opened for every tenant
	live   atomic.Pointer[[]config.TenantConfig]

	gh         *ghskills.Client
	agentRepos []string         // import.agent_repos, lower case
	now        func() time.Time // the clock of the import deadline
	budget     time.Duration    // what one scan or import may take in all
}

// Option changes how an Engine is built.
type Option func(*Engine)

// WithGitHub sets the client import from GitHub fetches with. Without it
// RepoScan and RepoImport say that import is not set up.
func WithGitHub(c *ghskills.Client) Option { return func(e *Engine) { e.gh = c } }

// WithAgentRepos sets the repositories an agent client may scan and import
// (import.agent_repos): owner/name, owner/* or *. It replaces the config's list.
func WithAgentRepos(list []string) Option {
	return func(e *Engine) {
		e.agentRepos = make([]string, len(list))
		for i, r := range list {
			e.agentRepos[i] = strings.ToLower(strings.TrimSpace(r))
		}
	}
}

// WithClock sets the clock of the import deadline, for tests.
func WithClock(now func() time.Time) Option { return func(e *Engine) { e.now = now } }

var _ skills.Service = (*Engine)(nil)

// New opens the store of tenant (cfg.DatabaseFor); tenant "" opens the shared database.
func New(ctx context.Context, cfg *config.Config, tenant string, opts ...Option) (*Engine, error) {
	st, err := store.Open(ctx, cfg.DatabaseFor(tenant))
	if err != nil {
		return nil, err
	}
	e := &Engine{cfg: cfg, st: st, tenant: skills.TenantID(tenant), now: time.Now, budget: repoBudget}
	WithAgentRepos(cfg.Import.AgentRepos)(e)
	for _, o := range opts {
		o(e)
	}
	return e, nil
}

func (e *Engine) SetTenants(list []config.TenantConfig) {
	list = slices.Clone(list)
	e.live.Store(&list)
}

func (e *Engine) tenants() []config.TenantConfig {
	if l := e.live.Load(); l != nil {
		return *l
	}
	return e.cfg.Tenancy.Tenants
}

// Close closes the store.
func (e *Engine) Close() error { return e.st.Close() }

// Sessions is the store of the web UI's browser sessions, for the web login:
// internal/web must not import the store.
func (e *Engine) Sessions() oidcsession.Store { return e.st.Sessions() }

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
	for _, tc := range e.tenants() {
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
	for _, tc := range e.tenants() {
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

// readOnlyText is what a login that may read but not write is told when it calls
// an editing method (C7).
const readOnlyText = "this login may read skills, not change them"

// allow checks that p holds role r in its tenant. A reader that calls an editing
// method gets the text of C7; every other refusal is a plain ErrForbidden.
func (e *Engine) allow(p skills.Principal, r skills.Role) error {
	a := e.access(p.TenantID)
	if a.Allows(p, r) {
		return nil
	}
	if r == skills.RoleWrite && a.Allows(p, skills.RoleRead) {
		return skills.Refused(skills.ErrForbidden, readOnlyText)
	}
	return fmt.Errorf("%w: %s needs the %s role in tenant %q", skills.ErrForbidden, p.Subject, r, p.TenantID)
}

// read checks role r and runs fn in a read transaction.
func (e *Engine) read(ctx context.Context, p skills.Principal, r skills.Role, fn func(*store.Tx) error) error {
	if err := e.allow(p, r); err != nil {
		return err
	}
	return e.st.Read(ctx, fn)
}

// write checks role r and runs fn in a write transaction. The role is checked
// before anything else, so a caller below it never learns whether its input is
// valid.
func (e *Engine) write(ctx context.Context, p skills.Principal, r skills.Role, fn func(*store.Tx) error) error {
	if err := e.allow(p, r); err != nil {
		return err
	}
	return e.st.Tx(ctx, fn)
}

// event appends an event of p; skill is nil for an event about no skill and data
// is any value that encodes as a JSON object (nil for none).
func (e *Engine) event(ctx context.Context, tx *store.Tx, p skills.Principal, skill *skills.SkillID, action string, data any) error {
	ev := store.NewEvent{Action: action, Actor: p.Subject, ActorName: p.Name, Agent: p.Agent}
	if skill != nil {
		ev.Skill = *skill
	}
	if data != nil {
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		ev.Data = raw
	}
	_, err := tx.InsertEvent(ctx, p.TenantID, ev)
	return err
}

// byOf names who did something from the columns of a row, as Principal.By does:
// "agents (implementor)" for an agent, "alice" for a person.
func byOf(actor, actorName, agent string) string {
	by := actorName
	if by == "" {
		by = actor
	}
	if agent != "" {
		by += " (" + agent + ")"
	}
	return by
}
