package auth_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/auth"
	"github.com/szymonrychu/any-skills/internal/auth/authtest"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func same(p skills.Principal) skills.Principal { return p }

func newVerifier(t *testing.T, iss *authtest.Issuer, c config.Claims, ten config.Tenancy, resolve func(skills.Principal) skills.Principal, opts ...auth.Option) *auth.Verifier {
	t.Helper()
	v, err := auth.New(context.Background(), config.Auth{OIDC: config.OIDC{Issuer: iss.URL, Audience: authtest.Audience}, Claims: c}, ten, resolve, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func authenticate(v *auth.Verifier, header, tenant string) (skills.Principal, error) {
	r, _ := http.NewRequest("GET", "http://example.com/", nil)
	if header != "" {
		r.Header.Set("Authorization", header)
	}
	if tenant != "" {
		r.Header.Set(skills.TenantHeader, tenant)
	}
	return v.Authenticate(r)
}

// unsigned builds a compact JWT with header alg and, for HS256, an HMAC keyed
// with key; for "none" the signature is empty.
func unsigned(t *testing.T, alg string, key []byte, claims map[string]any) string {
	t.Helper()
	enc := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	in := enc(map[string]string{"alg": alg, "kid": "k1"}) + "." + enc(claims)
	if alg == "none" {
		return in + "."
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte(in))
	return in + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func TestValidTokenMapsSubjectAndGroups(t *testing.T) {
	iss := authtest.New(t)
	v := newVerifier(t, iss, config.Claims{Groups: "realm_access.roles", GroupsPrefix: "/", GroupsMap: map[string]string{"idp-editors": "writers"}},
		config.Tenancy{DefaultTenant: "default"}, same)
	tok := iss.Token(t, map[string]any{"realm_access": map[string]any{"roles": []any{"/idp-editors", "readers", "*", ""}}})
	for _, scheme := range []string{"Bearer ", "bearer "} {
		p, err := authenticate(v, scheme+tok, "")
		if err != nil {
			t.Fatal(err)
		}
		if p.Subject != "alice" || p.TenantID != "default" || !slices.Equal(p.Groups, []string{"writers", "readers"}) || p.Admin || p.AllGroups {
			t.Fatalf("principal = %+v", p)
		}
	}
}

func TestRejectsExpiredWrongAudienceWrongIssuer(t *testing.T) {
	iss, other := authtest.New(t), authtest.New(t)
	v := newVerifier(t, iss, config.Claims{}, config.Tenancy{DefaultTenant: "default"}, same)
	now := time.Now()
	full := map[string]any{"iss": iss.URL, "aud": authtest.Audience, "sub": "alice", "exp": now.Add(time.Hour).Unix()}
	for _, tc := range []struct {
		name, header, reason string
	}{
		{"no token", "", "missing token"},
		{"basic auth", "Basic YTpi", "missing token"},
		{"not a jwt", "Bearer abc", "malformed token"},
		{"claims not json", "Bearer " + iss.Sign("not json"), "malformed token"},
		{"expired beyond skew", "Bearer " + iss.Token(t, map[string]any{"exp": now.Add(-time.Minute).Unix()}), "expired"},
		{"no exp", "Bearer " + iss.Token(t, map[string]any{"exp": nil}), "expired"},
		{"not yet valid", "Bearer " + iss.Token(t, map[string]any{"nbf": now.Add(time.Hour).Unix()}), "not yet valid"},
		{"wrong audience", "Bearer " + iss.Token(t, map[string]any{"aud": "someone-else"}), "bad audience"},
		{"wrong issuer", "Bearer " + iss.Token(t, map[string]any{"iss": "https://idp.example.com"}), "bad issuer"},
		{"foreign signing key", "Bearer " + other.Token(t, map[string]any{"iss": iss.URL}), "bad signature"},
		{"alg none", "Bearer " + unsigned(t, "none", nil, full), "unsupported algorithm"},
		{"alg HS256", "Bearer " + unsigned(t, "HS256", []byte("k1"), full), "unsupported algorithm"},
		{"no sub", "Bearer " + iss.Token(t, map[string]any{"sub": nil}), "missing subject"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := authenticate(v, tc.header, "")
			var ue *skills.Unauthenticated
			if !errors.Is(err, skills.ErrUnauthenticated) || !errors.As(err, &ue) || ue.Reason != tc.reason {
				t.Fatalf("err = %v, want unauthenticated %q", err, tc.reason)
			}
			for _, leak := range []string{"someone-else", "idp.example.com", "alice", iss.URL} {
				if strings.Contains(err.Error(), leak) {
					t.Fatalf("err %q carries the token or claim value %q", err, leak)
				}
			}
		})
	}
}

func TestTenantSelection(t *testing.T) {
	iss := authtest.New(t)
	claims := config.Claims{Groups: "groups", GroupsMap: map[string]string{"idp-acme": "acme-users"}}
	multi := newVerifier(t, iss, claims, config.Tenancy{DefaultTenant: "default", Tenants: []config.TenantConfig{
		{Name: "acme", Groups: []string{"acme-users", "acme-admins"}},
		{Name: "beta", Groups: []string{"beta-users"}},
	}}, same)
	single := newVerifier(t, iss, claims, config.Tenancy{DefaultTenant: "default"}, same)
	for _, tc := range []struct {
		name    string
		v       *auth.Verifier
		groups  []any
		header  string
		tenant  skills.TenantID // empty: skills.ErrForbidden
		granted []skills.TenantID
	}{
		{name: "one grant", v: multi, groups: []any{"idp-acme"}, tenant: "acme", granted: []skills.TenantID{"acme"}},
		{name: "several with header", v: multi, groups: []any{"acme-admins", "beta-users"}, header: "beta", tenant: "beta", granted: []skills.TenantID{"acme", "beta"}},
		{name: "several without header", v: multi, groups: []any{"acme-admins", "beta-users"}, granted: []skills.TenantID{"acme", "beta"}},
		{name: "header not granted", v: multi, groups: []any{"acme-users"}, header: "beta", granted: []skills.TenantID{"acme"}},
		{name: "no grant", v: multi, groups: []any{"others"}},
		{name: "no tenants config", v: single, groups: []any{"beta-users"}, header: "beta", tenant: "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := authenticate(tc.v, "Bearer "+iss.Token(t, map[string]any{"groups": tc.groups}), tc.header)
			if tc.tenant == "" {
				if !errors.Is(err, skills.ErrForbidden) {
					t.Fatalf("err = %v, want ErrForbidden", err)
				}
			} else if err != nil || p.TenantID != tc.tenant {
				t.Fatalf("principal = %+v, %v; want tenant %q", p, err, tc.tenant)
			}
			mapped := tc.v.MapClaims(map[string]any{"groups": tc.groups}, "alice")
			if got := tc.v.Tenants(mapped.Groups); !slices.Equal(got, tc.granted) {
				t.Fatalf("Tenants = %v, want %v", got, tc.granted)
			}
		})
	}
}

func TestResolveSetsAdmin(t *testing.T) {
	iss := authtest.New(t)
	resolve := func(p skills.Principal) skills.Principal { p.Admin = slices.Contains(p.Groups, "admins"); return p }
	v := newVerifier(t, iss, config.Claims{Groups: "groups"}, config.Tenancy{DefaultTenant: "default"}, resolve)
	for groups, admin := range map[string]bool{"admins": true, "readers": false} {
		p, err := authenticate(v, "Bearer "+iss.Token(t, map[string]any{"groups": groups}), "")
		if err != nil || p.Admin != admin {
			t.Fatalf("groups %q: principal = %+v, %v; want admin %v", groups, p, err, admin)
		}
	}
}

// clock is a settable test clock.
type clock struct{ t atomic.Int64 }

func (c *clock) now() time.Time { return time.Unix(0, c.t.Load()) }

// countKeys counts the requests that are not discovery (the JWKS fetches) and
// fails them while fail is set (a 503 or, with netErr, a network error).
type countKeys struct {
	n      atomic.Int32
	fail   atomic.Bool
	netErr bool
}

func (c *countKeys) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Path, "/.well-known/openid-configuration") {
		return http.DefaultTransport.RoundTrip(r)
	}
	c.n.Add(1)
	switch {
	case !c.fail.Load():
		return http.DefaultTransport.RoundTrip(r)
	case c.netErr:
		return nil, errors.New("connection refused")
	default:
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Status: "503 Service Unavailable",
			Header: http.Header{}, Body: http.NoBody, Request: r}, nil
	}
}

// floored builds a verifier for iss on a test clock with a counting key
// transport, and a call that authenticates one token.
func floored(t *testing.T, iss *authtest.Issuer, keys *countKeys) (*clock, func(string) error) {
	t.Helper()
	c := &clock{}
	c.t.Store(time.Now().UnixNano())
	v := newVerifier(t, iss, config.Claims{}, config.Tenancy{DefaultTenant: "default"}, same, auth.WithClock(c.now), auth.WithTransport(keys))
	return c, func(tok string) error {
		_, err := authenticate(v, "Bearer "+tok, "")
		return err
	}
}

// eventually retries f for up to 2s until it returns nil. go-oidc clears its
// in-flight key fetch only after waking the waiters, so a call right after a
// fetch can briefly share the finished fetch instead of starting one.
func eventually(f func() error) (err error) {
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if err = f(); err == nil || time.Now().After(deadline) {
			return err
		}
	}
}

func TestJWKSRefetchFloor(t *testing.T) {
	t.Run("rotation picked up once the floor passes", func(t *testing.T) {
		iss, keys := authtest.New(t), &countKeys{}
		c, call := floored(t, iss, keys)
		if err := call(iss.Token(t, nil)); err != nil {
			t.Fatal(err)
		}
		iss.Rotate(t)
		rotated := iss.Token(t, nil)
		if err := call(rotated); !errors.Is(err, skills.ErrUnauthenticated) {
			t.Fatalf("new kid within the floor: err = %v, want unauthenticated", err)
		}
		c.t.Add(int64(auth.KeyRefetchFloor))
		if err := eventually(func() error { return call(rotated) }); err != nil {
			t.Fatalf("new kid once the floor passed: %v", err)
		}
		if n := keys.n.Load(); n != 2 {
			t.Fatalf("key set fetched %d times, want 2", n)
		}
	})
	t.Run("forged signatures refetch once per floor", func(t *testing.T) {
		iss, other, keys := authtest.New(t), authtest.New(t), &countKeys{}
		_, call := floored(t, iss, keys)
		if err := call(iss.Token(t, nil)); err != nil {
			t.Fatal(err)
		}
		forged := other.Token(t, map[string]any{"iss": iss.URL})
		for range 5 {
			if err := call(forged); !errors.Is(err, skills.ErrUnauthenticated) {
				t.Fatalf("forged token: err = %v, want unauthenticated", err)
			}
		}
		if n := keys.n.Load(); n != 1 {
			t.Fatalf("key set fetched %d times within the floor, want 1", n)
		}
	})
	for name, netErr := range map[string]bool{"5xx": false, "network error": true} {
		t.Run("failed fetch floored on "+name, func(t *testing.T) {
			iss, keys := authtest.New(t), &countKeys{netErr: netErr}
			keys.fail.Store(true)
			c, call := floored(t, iss, keys)
			for range 5 {
				if err := call(iss.Token(t, nil)); !errors.Is(err, skills.ErrUnauthenticated) {
					t.Fatalf("issuer down: err = %v, want unauthenticated", err)
				}
			}
			if n := keys.n.Load(); n != 1 {
				t.Fatalf("down issuer asked %d times within the floor, want 1", n)
			}
			keys.fail.Store(false)
			c.t.Add(int64(auth.KeyRefetchFloor))
			if err := eventually(func() error { return call(iss.Token(t, nil)) }); err != nil {
				t.Fatalf("issuer back after the floor: %v", err)
			}
		})
	}
}
