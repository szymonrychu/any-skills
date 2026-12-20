package config

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// roles are the valid server roles.
var roles = []string{string(RoleAPI), string(RoleMCP), string(RoleUI)}

// wildcardGroup matches every role group; it is valid only in local.principal.groups.
const wildcardGroup = "*"

// agentRepoRe is one entry of import.agent_repos: owner/name, owner/* or *,
// lower case. The owner and name follow GitHub's rules (C12); the dot names
// are excluded by the caller.
var agentRepoRe = regexp.MustCompile(`^(\*|[a-z0-9](-?[a-z0-9]){0,38}/(\*|[a-z0-9._-]{1,100}))$`)

// PersonNameRe is what a shown name may look like: a person's preferred_username
// and every auth.agent_clients value. No spaces or brackets, so a name never
// reads like "agents (implementor)".
var PersonNameRe = regexp.MustCompile(`^[\p{L}\p{N}._@+-]{1,64}$`)

var tenantRe = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

// CheckTenant reports whether name is a valid tenant name; it wraps ErrInvalid.
func CheckTenant(name string) error {
	if !tenantRe.MatchString(name) {
		return fmt.Errorf("tenant %q must match %s: %w", name, tenantRe, ErrInvalid)
	}
	return nil
}

// problems collects validation messages.
type problems []error

func (p *problems) add(format string, a ...any) { *p = append(*p, fmt.Errorf(format, a...)) }

func (p problems) err() error {
	if len(p) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrInvalid, errors.Join(p...))
}

func (p *problems) oneOf(path, val string, allowed ...string) {
	if !slices.Contains(allowed, val) {
		p.add("%s: %q is not one of %v", path, val, allowed)
	}
}

// httpURL reports whether raw is an http or https URL with a host.
func httpURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https")
}

// Validate checks the configuration and reports every problem at once.
func (c Config) Validate() error {
	var p problems
	p.oneOf("database.driver", c.Database.Driver, "sqlite", "postgres")
	if c.Database.Driver == "postgres" && c.Database.URL == "" {
		p.add("database.url: required for the postgres driver")
	}
	if c.Database.URL == "" && c.Database.Driver == "sqlite" {
		p.add("database.url: required")
	}
	p.oneOf("log.level", c.Log.Level, "debug", "info", "warn", "error")
	p.oneOf("log.format", c.Log.Format, "text", "json")
	if iss := c.Auth.OIDC.Issuer; iss != "" {
		if u, err := url.Parse(iss); err != nil || u.Host == "" || u.Scheme != "https" && (u.Scheme != "http" || !Loopback(u.Hostname())) {
			p.add("auth.oidc.issuer: %q must be an https URL (http only on a loopback host)", iss)
		}
	}
	for _, from := range slices.Sorted(maps.Keys(c.Auth.Claims.GroupsMap)) {
		if to := c.Auth.Claims.GroupsMap[from]; to == "" || to == wildcardGroup {
			p.add("auth.claims.groups_map.%s: %q is not a group a token may grant (empty, or the wildcard reserved for local.principal.groups)", from, to)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(c.Auth.AgentClients)) {
		if id == "" || !PersonNameRe.MatchString(c.Auth.AgentClients[id]) {
			p.add("auth.agent_clients: client %q needs a name matching %s", id, PersonNameRe)
		}
	}
	for i, id := range c.Auth.ToolSyncClients {
		if id == "" {
			p.add("auth.tool_sync_clients[%d]: a client id may not be empty", i)
		}
	}
	if c.Server.InstructionsLimit < MinInstructionsLimit {
		p.add("server.instructions_limit: %d is below the least, %d", c.Server.InstructionsLimit, MinInstructionsLimit)
	}
	for i, r := range c.Import.AgentRepos {
		if !agentRepoRe.MatchString(r) || strings.HasSuffix(r, "/.") || strings.HasSuffix(r, "/..") {
			p.add("import.agent_repos[%d]: %q must be lower case owner/name, owner/* or *", i, r)
		}
	}
	if o := c.Export.OCI; o.Registry != "" {
		if o.Repository == "" {
			p.add("export.oci.repository: required when export.oci.registry is set")
		}
		if o.Interval < time.Second {
			p.add("export.oci.interval: %s is below the least, 1s", o.Interval)
		}
	}
	if !tenantRe.MatchString(c.Tenancy.DefaultTenant) {
		p.add("tenancy.default_tenant: %q must match %s", c.Tenancy.DefaultTenant, tenantRe)
	}
	seen := map[string]bool{}
	for i, t := range c.Tenancy.Tenants {
		path := fmt.Sprintf("tenancy.tenants[%d]", i)
		switch {
		case !tenantRe.MatchString(t.Name):
			p.add("%s.name: %q must match %s", path, t.Name, tenantRe)
		case seen[t.Name]:
			p.add("%s.name: %q is duplicated", path, t.Name)
		}
		seen[t.Name] = true
		if len(t.Groups) == 0 {
			p.add("%s.groups: at least one group required", path)
		}
		if slices.Contains(t.Groups, wildcardGroup) {
			p.add("%s.groups: group %q is reserved for local.principal.groups", path, wildcardGroup)
		}
		t.Access.validate(&p, path+".access")
	}
	c.validateFeed(&p)
	c.Access.validate(&p, "access")
	if c.Remote.URL != "" && !httpURL(c.Remote.URL) {
		p.add("remote.url: must be an http or https URL")
	}
	return p.err()
}

func (a Access) validate(p *problems, path string) {
	for _, r := range []struct {
		name   string
		groups []string
	}{{"readers", a.Readers}, {"writers", a.Writers}, {"admins", a.Admins}} {
		if slices.Contains(r.groups, wildcardGroup) {
			p.add("%s.%s: group %q is reserved for local.principal.groups", path, r.name, wildcardGroup)
		}
	}
}

func (c Config) validateRoles(p *problems) {
	for i, r := range c.Server.Roles {
		p.oneOf(fmt.Sprintf("server.roles[%d]", i), r, roles...)
	}
}

// Loopback reports whether host is localhost or a loopback IP.
func Loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ValidateServe checks what only a serving process needs, on top of Validate:
// known roles, and with an issuer the audience and the
// public URL (it names the protected resource), plus for the ui role the client
// id and a session key of at least 32 characters. Client commands never call it.
func (c Config) ValidateServe() error {
	var p problems
	c.validateRoles(&p)
	if c.Auth.OIDC.Issuer != "" {
		if c.Auth.OIDC.Audience == "" {
			p.add("auth.oidc.audience: required to serve when auth.oidc.issuer is set")
		}
		if c.Server.PublicURL == "" {
			p.add("server.public_url: required to serve when auth.oidc.issuer is set (it names the protected resource)")
		}
		if c.Server.Has(RoleUI) {
			if c.Auth.OIDC.ClientID == "" {
				p.add("auth.oidc.client_id: required to serve when auth.oidc.issuer is set and server.roles has ui (browser login)")
			}
			if len(c.UI.SessionKey) < 32 {
				p.add("ui.session_key: at least 32 characters required to serve when auth.oidc.issuer is set and server.roles has ui")
			}
		}
	}
	return p.err()
}

func (c Config) validateFeed(p *problems) {
	f := c.Tenancy.Feed
	for i, id := range f.Reserved {
		if !tenantRe.MatchString(id) {
			p.add("tenancy.feed.reserved[%d]: %q must match %s", i, id, tenantRe)
		}
	}
	if f.URL == "" {
		return
	}
	if !httpURL(f.URL) {
		p.add("tenancy.feed.url: %q must be an http or https URL", f.URL)
	}
	if f.TokenFile == "" {
		p.add("tenancy.feed.token_file: required when tenancy.feed.url is set")
	}
	if len(c.Tenancy.Tenants) == 0 {
		p.add("tenancy.feed.url: needs at least one declared tenant in tenancy.tenants")
	}
	if f.Every < time.Second {
		p.add("tenancy.feed.every: %s is below the least, 1s", f.Every)
	}
	if f.Stale <= f.Every {
		p.add("tenancy.feed.stale: %s must be more than tenancy.feed.every", f.Stale)
	}
	if len(f.Groups) == 0 {
		p.add("tenancy.feed.groups: at least one group required when tenancy.feed.url is set")
	}
	if slices.Contains(f.Groups, wildcardGroup) {
		p.add("tenancy.feed.groups: group %q is reserved for local.principal.groups", wildcardGroup)
	}
}
