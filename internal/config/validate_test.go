package config_test

import (
	"strings"
	"testing"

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
		{"wildcard in access", "access: {approvers: ['*']}", "access.approvers"},
		{"wildcard in tenant access", "tenancy: {tenants: [{name: a, groups: [g], access: {admins: ['*']}}]}", "tenancy.tenants[0].access.admins"},
		{"http issuer", "auth: {oidc: {issuer: 'http://idp.example.com'}}", "auth.oidc.issuer"},
		{"bad remote url", "remote: {url: 'ftp://x'}", "remote.url"},
		{"bad rag url", "rag: {url: 'rag.example.com'}", "rag.url"},
		{"rag token over cleartext", "rag: {url: 'http://rag.example.com', token: t}", "rag.token"},
		{"rag token and client secret", "rag: {url: 'https://rag.example.com', token: t, client_secret: s, token_url: 'https://idp.example.com/token', client_id: c}", "rag.client_secret"},
		{"token url without client secret", "rag: {url: 'https://rag.example.com', token_url: 'https://idp.example.com/token', client_id: c}", "rag.client_secret"},
		{"client id without client secret", "rag: {url: 'https://rag.example.com', client_id: c}", "rag.client_secret"},
		{"client secret without token url", "rag: {url: 'https://rag.example.com', client_secret: s, client_id: c}", "rag.token_url"},
		{"client secret without client id", "rag: {url: 'https://rag.example.com', client_secret: s, token_url: 'https://idp.example.com/token'}", "rag.client_id"},
		{"cleartext token url", "rag: {url: 'https://rag.example.com', client_secret: s, client_id: c, token_url: 'http://auth.example/token'}", "rag.token_url"},
		{"client secret over cleartext rag url", "rag: {url: 'http://rag.example.com', client_secret: s, client_id: c, token_url: 'https://idp.example.com/token'}", "rag.client_secret"},
		{"empty collection", "rag: {collection: ''}", "rag.collection"},
		{"short interval", "rag: {interval: 500ms}", "rag.interval"},
		{"bad log level", "log: {level: loud}", "log.level"},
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

func TestValidateAccepts(t *testing.T) {
	path := writeYAML(t, `
auth: {oidc: {issuer: "http://localhost:9000"}}
local: {principal: {subject: me, groups: ["*"]}}
rag: {url: "http://127.0.0.1:7878", token: t}
tenancy:
  tenants:
    - {name: a, groups: [g], access: {approvers: [lead]}}
`)
	if _, _, err := config.Load(config.Options{Path: path}); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}

func TestValidateAcceptsClientCredentials(t *testing.T) {
	path := writeYAML(t, `
rag: {url: "https://rag.example.com", client_id: skills, client_secret: s, token_url: "https://idp.example.com/token"}
`)
	if _, _, err := config.Load(config.Options{Path: path}); err != nil {
		t.Fatalf("valid client credentials rejected: %v", err)
	}
}

func TestValidateReportsEveryProblem(t *testing.T) {
	_, _, err := config.Load(config.Options{Path: writeYAML(t, "log: {level: loud}\nrag: {collection: ''}\n")})
	if err == nil || !strings.Contains(err.Error(), "log.level") || !strings.Contains(err.Error(), "rag.collection") {
		t.Errorf("want both problems, got %v", err)
	}
}

func TestValidateServe(t *testing.T) {
	okAuth := func() config.Config {
		c := config.Default()
		c.Auth.OIDC = config.OIDC{Issuer: "https://idp.example.com", Audience: "skills", ClientID: "cid"}
		c.Server.PublicURL = "https://skills.example.com"
		c.UI.SessionKey = strings.Repeat("k", 32)
		c.RAG.URL = "https://rag.example.com"
		return c
	}
	tests := []struct {
		name   string
		mutate func(*config.Config)
		want   string
	}{
		{"unknown role", func(c *config.Config) { c.Server.Roles = []string{"web"} }, "server.roles"},
		{"worker without rag url", func(c *config.Config) { c.RAG.URL = ""; c.Server.Roles = []string{"api", "worker"} }, "rag.url"},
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
		t.Errorf("no auth, no worker: nothing more is required: %v", err)
	}
	c := okAuth()
	c.Server.Roles = []string{"api"}
	c.UI.SessionKey, c.Auth.OIDC.ClientID = "", ""
	if err := c.ValidateServe(); err != nil {
		t.Errorf("session key and client id are ui-only: %v", err)
	}
}
