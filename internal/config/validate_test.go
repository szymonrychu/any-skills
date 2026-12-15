package config_test

import (
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/cli"
	"github.com/szymonrychu/any-skills/internal/config"
)

func TestValidateRejects(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want string
	}{
		{"unknown driver", "database: {driver: mysql}", "database.driver"},
		{"postgres without url", "database: {driver: postgres, url: ''}", "database.url"},
		{"bad tenant name", "tenancy: {tenants: [{name: Acme, groups: [g]}]}", "tenancy.tenants[0].name"},
		{"duplicate tenant", "tenancy: {tenants: [{name: a, groups: [g]}, {name: a, groups: [h]}]}", "duplicated"},
		{"tenant without groups", "tenancy: {tenants: [{name: a}]}", "tenancy.tenants[0].groups"},
		{"tenant wildcard group", "tenancy: {tenants: [{name: a, groups: ['*']}]}", "tenancy.tenants[0].groups"},
		{"bad default tenant", "tenancy: {default_tenant: 'A b'}", "tenancy.default_tenant"},
		{"wildcard in access", "access: {writers: ['*']}", "access.writers"},
		{"wildcard in tenant access", "tenancy: {tenants: [{name: a, groups: [g], access: {admins: ['*']}}]}", "tenancy.tenants[0].access.admins"},
		{"http issuer", "auth: {oidc: {issuer: 'http://idp.example.com'}}", "auth.oidc.issuer"},
		{"bad remote url", "remote: {url: 'ftp://x'}", "remote.url"},
		{"bad log level", "log: {level: loud}", "log.level"},
		{"session ttl too short", "ui: {session_ttl: 4m59s}", "ui.session_ttl"},
		{"session ttl too long", "ui: {session_ttl: 24h1s}", "ui.session_ttl"},
		{"session ttl zero", "ui: {session_ttl: 0s}", "ui.session_ttl"},
		{"session ttl not a duration", "ui: {session_ttl: soon}", "session_ttl"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := config.Load(config.Options{Path: writeYAML(t, tt.yaml+"\n")})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want error containing %q, got %v", tt.want, err)
			}
			if !errorsIs(err, config.ErrInvalid) {
				t.Errorf("want ErrInvalid: %v", err)
			}
		})
	}
}

func TestSessionTTLDefaultAndBounds(t *testing.T) {
	cfg, _, err := config.Load(config.Options{Path: writeYAML(t, "log: {level: info}\n")})
	if err != nil || cfg.UI.SessionTTL != 8*time.Hour {
		t.Fatalf("default session_ttl = %v, %v; want 8h", cfg.UI.SessionTTL, err)
	}
	for _, v := range []string{"5m", "90m", "24h"} {
		if _, _, err = config.Load(config.Options{Path: writeYAML(t, "ui: {session_ttl: "+v+"}\n")}); err != nil {
			t.Errorf("session_ttl %s rejected: %v", v, err)
		}
	}
	_, _, err = config.Load(config.Options{Path: writeYAML(t, "ui: {session_ttl: 1m}\n")})
	if err == nil || !strings.Contains(err.Error(), "between 5m and 24h") {
		t.Errorf("message = %v, want it to name the bounds", err)
	}
	t.Setenv("ANY_SKILLS_UI__SESSION_TTL", "30m")
	if cfg, _, err = config.Load(config.Options{}); err != nil || cfg.UI.SessionTTL != 30*time.Minute {
		t.Errorf("env session_ttl = %v, %v; want 30m", cfg.UI.SessionTTL, err)
	}
}

func TestValidateAccepts(t *testing.T) {
	path := writeYAML(t, `
auth: {oidc: {issuer: "http://localhost:9000"}}
local: {principal: {subject: me, groups: ["*"]}}
tenancy:
  tenants:
    - {name: a, groups: [g], access: {writers: [lead]}}
`)
	if _, _, err := config.Load(config.Options{Path: path}); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}

func TestValidateReportsEveryProblem(t *testing.T) {
	_, _, err := config.Load(config.Options{Path: writeYAML(t, "log: {level: loud}\ndatabase: {driver: mysql}\n")})
	if err == nil || !strings.Contains(err.Error(), "log.level") || !strings.Contains(err.Error(), "database.driver") {
		t.Errorf("want both problems, got %v", err)
	}
}

func TestValidateServe(t *testing.T) {
	okAuth := func() config.Config {
		c := config.Default()
		c.Auth.OIDC = config.OIDC{Issuer: "https://idp.example.com", Audience: "skills", ClientID: "cid"}
		c.Server.PublicURL = "https://skills.example.com"
		c.UI.SessionKey = strings.Repeat("k", 32)
		return c
	}
	tests := []struct {
		name   string
		mutate func(*config.Config)
		want   string
	}{
		{"unknown role", func(c *config.Config) { c.Server.Roles = []string{"web"} }, "server.roles"},
		{"auth without public url", func(c *config.Config) { c.Server.PublicURL = "" }, "server.public_url"},
		{"ui without client id", func(c *config.Config) { c.Server.Roles = []string{"api", "ui"}; c.Auth.OIDC.ClientID = "" }, "auth.oidc.client_id"},
		{"ui with short session key", func(c *config.Config) { c.Server.Roles = []string{"api", "ui"}; c.UI.SessionKey = "short" }, "ui.session_key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := okAuth()
			tt.mutate(&c)
			err := c.ValidateServe()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want %q, got %v", tt.want, err)
			}
		})
	}
	if err := okAuth().ValidateServe(); err != nil {
		t.Errorf("complete serve config rejected: %v", err)
	}
	if err := config.Default().ValidateServe(); err != nil {
		t.Errorf("no auth: nothing more is required: %v", err)
	}
	c := okAuth()
	c.Server.Roles = []string{"api"}
	c.UI.SessionKey, c.Auth.OIDC.ClientID = "", ""
	if err := c.ValidateServe(); err != nil {
		t.Errorf("session key and client id are ui-only: %v", err)
	}
}

func TestAgentReposConfig(t *testing.T) {
	load := func(entry string) error {
		_, _, err := config.Load(config.Options{Path: writeYAML(t, "import: {agent_repos: ["+entry+"]}\n")})
		return err
	}
	for _, ok := range []string{"mattpocock/skills", "owner/*", "'*'", "o-w/n.a_m-e", "a/b"} {
		if err := load(ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"Owner/Name", "owner/Name", "a/b/c", "owner/", "/name", "'*/x'", "owner/na*", "''", "owner", "-a/b", "a--b/c", "owner/..", "owner/.", "'* '", "https://github.com/a/b", "a b/c"} {
		err := load(bad)
		if err == nil || !strings.Contains(err.Error(), "import.agent_repos") || !errorsIs(err, config.ErrInvalid) {
			t.Errorf("%s: want a config error naming import.agent_repos, got %v", bad, err)
			continue
		}
		if got := cli.ExitCode(&cli.ConfigError{Err: err}); got != cli.ExitConfig {
			t.Errorf("%s: exit code %d", bad, got)
		}
	}
	if d := config.Default().Import.AgentRepos; len(d) != 0 {
		t.Errorf("default = %v, want empty", d)
	}
}

func TestInstructionsLimitBounds(t *testing.T) {
	if got := config.Default().Server.InstructionsLimit; got != 2048 {
		t.Fatalf("default = %d", got)
	}
	for limit, ok := range map[string]bool{"511": false, "0": false, "-1": false, "512": true, "2048": true, "100000": true} {
		_, _, err := config.Load(config.Options{Path: writeYAML(t, "server: {instructions_limit: "+limit+"}\n")})
		if ok && err != nil {
			t.Errorf("%s refused: %v", limit, err)
		}
		if !ok {
			if err == nil || !strings.Contains(err.Error(), "server.instructions_limit") || !errorsIs(err, config.ErrInvalid) {
				t.Errorf("%s: want config error, got %v", limit, err)
			} else if got := cli.ExitCode(&cli.ConfigError{Err: err}); got != cli.ExitConfig {
				t.Errorf("%s: exit code %d", limit, got)
			}
		}
	}
}

func TestAgentClientsConfig(t *testing.T) {
	load := func(body string) error {
		_, _, err := config.Load(config.Options{Path: writeYAML(t, body)})
		return err
	}
	if err := load("auth: {agent_clients: {agent-proxy: agents}}\n"); err != nil {
		t.Errorf("valid map refused: %v", err)
	}
	for _, bad := range []string{"{'': x}", "{a: ''}", "{a: 'x (y)'}", "{a: 'x y'}", "{a: \"x\\ny\"}"} {
		if err := load("auth: {agent_clients: " + bad + "}\n"); err == nil || !strings.Contains(err.Error(), "auth.agent_clients") {
			t.Errorf("%s: got %v", bad, err)
		}
	}
}
