package api_test

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/auth"
	"github.com/szymonrychu/any-skills/internal/auth/authtest"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func TestToolSyncIsForListedClients(t *testing.T) {
	cfg := config.Default()
	cfg.Database = config.Database{Driver: "sqlite", URL: "file:" + filepath.Join(t.TempDir(), "skills.db")}
	cfg.Access = config.Access{Readers: []string{"r"}, Writers: []string{"w"}, Admins: []string{"adm"}}
	e, err := engine.New(t.Context(), &cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	iss := authtest.New(t)
	v, err := auth.New(t.Context(), config.Auth{
		OIDC:            config.OIDC{Issuer: iss.URL, Audience: authtest.Audience},
		Claims:          config.Claims{Groups: "groups"},
		AgentClients:    map[string]string{"agent-proxy": "agents", "other": "others"},
		ToolSyncClients: []string{"agent-proxy"},
	}, config.Tenancy{DefaultTenant: "t1"}, func(p skills.Principal) skills.Principal { return e.Resolve(p) })
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(api.New(api.Options{Service: e, Auth: v.Authenticate}).Handler())
	defer ts.Close()
	as := func(azp string) map[string]string {
		return map[string]string{"Authorization": "Bearer " + iss.Token(t, map[string]any{"azp": azp, "groups": []string{"w"}})}
	}
	const body = `{"tools":[{"name":"session_find","description":"Find","formerly":["session_search"]}]}`

	if code, out := request(t, "PUT", ts.URL+"/api/v1/tools/any-agents", "application/json", body, as("other")); code != 403 {
		t.Fatalf("unlisted client = %d %s", code, out)
	}
	if code, out := request(t, "PUT", ts.URL+"/api/v1/tools/any-agents", "application/json", body, as("agent-proxy")); code != 204 {
		t.Fatalf("listed client = %d %s", code, out)
	}
	code, out := request(t, "GET", ts.URL+"/api/v1/tools?server=any-agents", "", "", as("other"))
	if code != 200 || !strings.Contains(out, `"name":"session_find"`) || !strings.Contains(out, `"used_by":[]`) {
		t.Errorf("list = %d %s", code, out)
	}

	if code, out := request(t, "POST", ts.URL+"/api/v1/tools/any-agents/session_find/rename", "application/json", `{"to":"x"}`, as("agent-proxy")); code != 403 {
		t.Errorf("rename by a sync client = %d %s", code, out)
	}
}
