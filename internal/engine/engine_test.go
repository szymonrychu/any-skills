package engine_test

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

const tenantA skills.TenantID = "a"

// newEngine opens an engine on a temp SQLite file; edit changes the config first.
func newEngine(t testing.TB, edit ...func(*config.Config)) *engine.Engine {
	t.Helper()
	cfg := config.Default()
	cfg.Database = config.Database{Driver: "sqlite", URL: "file:" + filepath.Join(t.TempDir(), "skills.db")}
	cfg.Access = config.Access{Readers: []string{"r"}, Writers: []string{"w"}, Admins: []string{"adm"}}
	for _, f := range edit {
		f(&cfg)
	}
	e, err := engine.New(t.Context(), &cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

func who(tenant skills.TenantID, groups ...string) skills.Principal {
	return skills.Principal{Subject: "u-" + string(tenant), TenantID: tenant, Groups: groups}
}

func TestRolesPerPrincipal(t *testing.T) {
	e := newEngine(t)
	tests := []struct {
		name string
		p    skills.Principal
		want []skills.Role
	}{
		{"stranger", who(tenantA, "x"), nil},
		{"reader", who(tenantA, "r"), []skills.Role{skills.RoleRead}},
		{"writer", who(tenantA, "w"), []skills.Role{skills.RoleRead, skills.RoleWrite}},
		{"admin", who(tenantA, "adm"), []skills.Role{skills.RoleRead, skills.RoleWrite, skills.RoleAdmin}},
		{"all groups", skills.Principal{Subject: "local", TenantID: tenantA, AllGroups: true}, []skills.Role{skills.RoleRead, skills.RoleWrite, skills.RoleAdmin}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := e.Roles(t.Context(), tc.p)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("roles = %v (%v), want %v", got, err, tc.want)
			}
		})
	}
}

func TestTenantAccessBlockReplacesTheTopLevelOne(t *testing.T) {
	e := newEngine(t, func(c *config.Config) {
		c.Tenancy.Tenants = []config.TenantConfig{
			{Name: "a", Groups: []string{"ga"}, Access: config.Access{Writers: []string{"a-writers"}}},
			{Name: "b", Groups: []string{"gb"}},
		}
	})
	roles := func(p skills.Principal) []skills.Role {
		r, err := e.Roles(t.Context(), p)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if got := roles(who("a", "a-writers")); !slices.Equal(got, []skills.Role{skills.RoleRead, skills.RoleWrite}) {
		t.Errorf("tenant a's own block: %v", got)
	}
	if got := roles(who("a", "w")); len(got) != 0 {
		t.Errorf("the top-level writers must not apply in tenant a: %v", got)
	}
	if got := roles(who("b", "w")); !slices.Equal(got, []skills.Role{skills.RoleRead, skills.RoleWrite}) {
		t.Errorf("tenant b falls back to the top-level block: %v", got)
	}
}

func TestTenantsListsLocalThenDeclaredThenDefault(t *testing.T) {
	declared := func(c *config.Config) {
		c.Tenancy.Tenants = []config.TenantConfig{{Name: "a", Groups: []string{"g"}}, {Name: "b", Groups: []string{"g"}}}
	}
	if got := newEngine(t, declared).Tenants(); !slices.Equal(got, []skills.TenantID{"a", "b"}) {
		t.Errorf("declared: %v", got)
	}
	if got := newEngine(t).Tenants(); !slices.Equal(got, []skills.TenantID{"default"}) {
		t.Errorf("default: %v", got)
	}
}

func TestSetTenantsAddsAFeedTenantWithTheTopLevelAccess(t *testing.T) {
	declared := config.TenantConfig{Name: "a", Groups: []string{"g"}, Access: config.Access{Writers: []string{"a-writers"}}}
	e := newEngine(t, func(c *config.Config) { c.Tenancy.Tenants = []config.TenantConfig{declared} })
	e.SetTenants([]config.TenantConfig{declared, {Name: "p1", Groups: []string{"g"}}})
	if got := e.Tenants(); !slices.Equal(got, []skills.TenantID{"a", "p1"}) {
		t.Errorf("Tenants = %v", got)
	}
	roles, err := e.Roles(t.Context(), skills.Principal{TenantID: "p1", Groups: []string{"w"}})
	if err != nil || !slices.Equal(roles, []skills.Role{skills.RoleRead, skills.RoleWrite}) {
		t.Errorf("feed tenant roles = %v, %v", roles, err)
	}
	e.SetTenants([]config.TenantConfig{declared})
	if got := e.Tenants(); !slices.Equal(got, []skills.TenantID{"a"}) {
		t.Errorf("after the drop: %v", got)
	}
}

func TestLocalPrincipalHoldsEveryRoleAndIsResolved(t *testing.T) {
	e := newEngine(t)
	p := e.LocalPrincipal()
	if p.Subject != "local" || p.TenantID != "default" || !p.Admin {
		t.Fatalf("local principal %+v", p)
	}
	if got, _ := e.Roles(t.Context(), p); !slices.Equal(got, skills.Roles) {
		t.Fatalf("local roles %v", got)
	}
}

func TestResolveSetsAdminFromTheAdminGroup(t *testing.T) {
	e := newEngine(t)
	if !e.Resolve(who(tenantA, "adm")).Admin {
		t.Error("admin group not resolved to Admin")
	}
	if e.Resolve(who(tenantA, "w")).Admin {
		t.Error("writer resolved to Admin")
	}
}

func TestPingReachesTheStore(t *testing.T) {
	if err := newEngine(t).Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}
