package client_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/client"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/login"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// fake records its calls and returns err.
type fake struct {
	skills.Service
	calls []string
	roles []skills.Role
	err   error
}

func (f *fake) Roles(_ context.Context, p skills.Principal) ([]skills.Role, error) {
	f.calls = append(f.calls, "Roles "+p.Subject)
	return f.roles, f.err
}

// serve runs the real api over f and returns a client for it.
func serve(t *testing.T, f *fake, auth api.Authenticator) *client.Service {
	t.Helper()
	if auth == nil {
		auth = api.Local(skills.Principal{Subject: "remote-me"})
	}
	ts := httptest.NewServer(api.New(api.Options{Service: f, Auth: auth}).Handler())
	t.Cleanup(ts.Close)
	c, err := client.New(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestWhoamiAndRolesAnswerWithTheRemotesView(t *testing.T) {
	f := &fake{roles: []skills.Role{skills.RoleRead, skills.RoleWrite}}
	c := serve(t, f, nil)
	w, err := c.Whoami(t.Context())
	if err != nil || w.Subject != "remote-me" || !slices.Equal(w.Roles, f.roles) {
		t.Fatalf("whoami %+v (%v)", w, err)
	}
	roles, err := c.Roles(t.Context(), skills.Principal{Subject: "ignored"})
	if err != nil || !slices.Equal(roles, f.roles) || !slices.Equal(f.calls, []string{"Roles remote-me", "Roles remote-me"}) {
		t.Fatalf("roles %v (%v) calls %q", roles, err, f.calls)
	}
}

func TestSentinelsSurviveTheHop(t *testing.T) {
	tests := []struct {
		status int
		body   string
		kind   string
		want   error
	}{
		{http.StatusUnauthorized, "unauthenticated", "", skills.ErrUnauthenticated},
		{http.StatusForbidden, "forbidden", "", skills.ErrForbidden},
		{http.StatusNotFound, "not found", "", skills.ErrNotFound},
		{http.StatusConflict, "already exists", "exists", skills.ErrExists},
		{http.StatusConflict, "conflict", "", skills.ErrConflict},
		{http.StatusBadRequest, "bad input", "", skills.ErrInvalid},
		{http.StatusNotImplemented, "not implemented", "", skills.ErrNotImplemented},
	}
	for _, tc := range tests {
		t.Run(tc.want.Error(), func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprintf(w, `{"error":%q,"kind":%q}`, tc.body, tc.kind)
			}))
			t.Cleanup(ts.Close)
			c, err := client.New(ts.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.Roles(context.Background(), skills.Principal{})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err %v is not %v", err, tc.want)
			}
			if tc.want == skills.ErrExists && errors.Is(err, skills.ErrConflict) {
				t.Fatalf("409 already exists must not be ErrConflict: %v", err)
			}
			if tc.want == skills.ErrConflict && errors.Is(err, skills.ErrExists) {
				t.Fatalf("409 conflict must not be ErrExists: %v", err)
			}
		})
	}
	f := &fake{err: errors.New("boom")}
	_, err := serve(t, f, nil).Roles(context.Background(), skills.Principal{})
	if err == nil || !strings.Contains(err.Error(), "500") || strings.Contains(err.Error(), "boom") {
		t.Fatalf("unexpected err %v", err)
	}
}

func TestTenantHeaderSent(t *testing.T) {
	var got []string
	c := serve(t, &fake{}, func(r *http.Request) (skills.Principal, error) {
		got = append(got, r.Header.Get(skills.TenantHeader))
		return skills.Principal{}, nil
	})
	ctx := context.Background()
	if _, err := c.Roles(ctx, skills.Principal{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.WithTenant("acme").Roles(ctx, skills.Principal{}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "" || got[1] != "acme" {
		t.Fatalf("headers %q", got)
	}
}

func TestBearerTokenSent(t *testing.T) {
	var got string
	ts := httptest.NewServer(api.New(api.Options{Service: &fake{}, Auth: func(r *http.Request) (skills.Principal, error) {
		got = r.Header.Get("Authorization")
		return skills.Principal{}, nil
	}}).Handler())
	defer ts.Close()
	c, err := client.New(ts.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Roles(context.Background(), skills.Principal{}); err != nil || got != "Bearer tok" {
		t.Fatalf("err %v header %q", err, got)
	}
}

func TestRefusesPlainHTTPNonLoopback(t *testing.T) {
	for _, tc := range []struct {
		url, token string
		ok         bool
	}{
		{"http://skills.example", "tok", false},
		{"http://skills.example", "", true},
		{"https://skills.example", "tok", true},
		{"http://127.0.0.1:8080", "tok", true},
		{"http://localhost:8080", "tok", true},
		{"ftp://skills.example", "", false},
		{"https://u:p@skills.example", "", false},
	} {
		_, err := client.New(tc.url, tc.token)
		if (err == nil) != tc.ok || (err != nil && !errors.Is(err, config.ErrInvalid)) {
			t.Errorf("%s token=%q: err %v, want ok=%v", tc.url, tc.token, err, tc.ok)
		}
	}
}

func TestRedirectsAreRefused(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer ts.Close()
	c, err := client.New(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Roles(context.Background(), skills.Principal{}); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("err %v", err)
	}
}

func TestOpenPrefersEnvTokenOverCache(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cache, err := login.DefaultCache()
	if err != nil {
		t.Fatal(err)
	}
	var got string
	ts := httptest.NewServer(api.New(api.Options{Service: &fake{}, Auth: func(r *http.Request) (skills.Principal, error) {
		got = r.Header.Get("Authorization")
		return skills.Principal{}, nil
	}}).Handler())
	defer ts.Close()
	if err := cache.Save(ts.URL, login.Entry{AccessToken: "cached"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ env, want string }{{"env", "Bearer env"}, {"", "Bearer cached"}} {
		cfg := &config.Config{Remote: config.Remote{URL: ts.URL, Token: c.env}}
		svc, _, err := client.Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Roles(context.Background(), skills.Principal{}); err != nil || got != c.want {
			t.Fatalf("err %v header %q want %q", err, got, c.want)
		}
	}
}
