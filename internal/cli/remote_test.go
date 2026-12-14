package cli_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/cli"
	"github.com/szymonrychu/any-skills/internal/client"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// remoteSession serves a real engine through the api and returns a session
// whose CLI proxies to it through the real client.
func remoteSession(t *testing.T) *session {
	t.Helper()
	server := newSession(t, "")
	path := filepath.Join(t.TempDir(), "server.yaml")
	if err := os.WriteFile(path, []byte(server.yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := config.Load(config.Options{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	e, err := engine.New(context.Background(), cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	ts := httptest.NewServer(api.New(api.Options{Service: e, Auth: api.Local(e.LocalPrincipal())}).Handler())
	t.Cleanup(ts.Close)
	s := newSession(t, "remote: {url: '"+ts.URL+"'}\n")
	s.opts = []cli.RootOption{cli.WithRemote(client.Open)}
	return s
}

func TestRemoteWhoamiIsTheServersView(t *testing.T) {
	s := remoteSession(t)
	var who skills.Whoami
	if err := json.Unmarshal([]byte(s.mustRun("-o", "json", "whoami")), &who); err != nil {
		t.Fatal(err)
	}
	if who.Subject != "local" || who.TenantID != "default" || !who.Admin || len(who.Roles) != 3 {
		t.Fatalf("whoami %+v", who)
	}
}
